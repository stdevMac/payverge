package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/analytics"
	"github.com/stdevmac/payverge/backend/internal/database"
)

// One table splits a 200.00 bill four ways after midnight: that is one bill, on the
// date its service day started, in the email and in Telegram. Telegram has its own
// switch: it needs no email report, waits for the venue's morning and sends once.
func TestReportsCountBillsOfTheServiceDay(t *testing.T) {
	db, business := setupPluginNotificationOutboxTestDB(t)
	require.NoError(t, db.GetGorm().AutoMigrate(&database.Bill{}, &database.Payment{}, &database.PaymentAdjustment{}, &database.AlternativePayment{}, &database.Order{}, &database.Plugin{}, &database.BusinessPlugin{}, &database.TableReservation{}))
	require.NoError(t, db.GetGorm().Exec("CREATE TABLE bill_items (id TEXT, bill_id INTEGER, menu_item_id TEXT, name TEXT, price REAL, quantity INTEGER, item_type TEXT, parent_bundle_id INTEGER, subtotal REAL)").Error)
	loc, err := time.LoadLocation("Europe/Madrid")
	require.NoError(t, err)
	require.NoError(t, db.GetGorm().Model(business).Updates(map[string]any{
		"timezone": loc.String(), "service_day_start_minute": 240, "email": "owner@example.test",
		"default_language": "en", "display_currency": "EUR",
		"created_at": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error)

	paidAt := time.Date(2026, 8, 16, 1, 30, 0, 0, loc).UTC()
	bill := database.Bill{BusinessID: business.ID, BillNumber: "B-1", TotalAmount: 20000, PaidAmount: 20000, Status: database.BillStatusPaid, CreatedAt: paidAt, ClosedAt: &paidAt}
	require.NoError(t, db.GetGorm().Create(&bill).Error)
	for _, tx := range []string{"a", "b", "c", "d"} {
		require.NoError(t, db.GetGorm().Create(&database.Payment{
			BillID: bill.ID, PayerAddr: "0x" + tx, Amount: 5000, TxHash: tx, Status: database.PaymentStatusConfirmed,
			PaymentMethod: "crypto", ConfirmedAt: &paidAt, CreatedAt: paidAt,
		}).Error)
	}

	start := time.Date(2026, 8, 15, 4, 0, 0, 0, loc).UTC()
	renderer := reportAnalyticsRenderer{db: db, analytics: analytics.NewAnalyticsService(db)}
	for _, tc := range []struct {
		frequency database.ReportFrequency
		days      int
	}{{database.ReportFrequencyDaily, 1}, {database.ReportFrequencyWeekly, 7}} {
		message, err := renderer.Render(context.Background(),
			database.ReportSchedule{BusinessID: business.ID, Frequency: tc.frequency, Timezone: "UTC"},
			database.ReportDelivery{WindowStart: start, WindowEnd: start.AddDate(0, 0, tc.days)})
		require.NoError(t, err)
		assert.Equal(t, "1", message.TotalOrders, tc.frequency)
		assert.Equal(t, "EUR 200.00", message.TotalRevenue, tc.frequency)
		assert.Equal(t, "EUR 200.00", message.AverageBill, tc.frequency)
		assert.Equal(t, "August 15, 2026", message.ReportDate, tc.frequency)
	}

	queued := func() []database.PluginNotificationDelivery {
		t.Helper()
		var rows []database.PluginNotificationDelivery
		require.NoError(t, db.GetGorm().Find(&rows).Error)
		return rows
	}
	require.Empty(t, queued(), "the email report does not send Telegram messages")

	for hour, status := range map[int]string{13: "confirmed", 20: "waitlist", 21: "completed", 22: "cancelled"} {
		require.NoError(t, db.GetGorm().Create(&database.TableReservation{
			BusinessID: business.ID, CustomerName: "Guest", PartySize: 2, Status: status,
			ReservationTime: time.Date(2026, 8, 15, hour, 0, 0, 0, loc).UTC(),
		}).Error)
	}
	plugin := database.Plugin{Name: "telegram", DisplayName: "Telegram", Category: "notifications", IsActive: true}
	require.NoError(t, db.GetGorm().Create(&plugin).Error)
	connection := database.BusinessPlugin{BusinessID: business.ID, PluginID: plugin.ID, IsEnabled: true}
	require.NoError(t, db.GetGorm().Create(&connection).Error)
	setConfig := func(config string) {
		t.Helper()
		require.NoError(t, db.GetGorm().Model(&connection).Update("config", config).Error)
	}

	rs := NewReportScheduler(db, nil, analytics.NewAnalyticsService(db))
	morning := time.Date(2026, 8, 16, 8, 0, 0, 0, loc)
	setConfig(`{"is_connected":true,"chat_id":"42","notifications":{"daily_summary":false}}`)
	rs.enqueueTelegramDailySummaries(morning)
	require.Empty(t, queued(), "switched off")
	setConfig(`{"is_connected":true,"chat_id":"42","notifications":{"daily_summary":true}}`)
	rs.enqueueTelegramDailySummaries(morning.Add(-time.Minute))
	require.Empty(t, queued(), "too early")

	rs.enqueueTelegramDailySummaries(morning)
	rs.enqueueTelegramDailySummaries(morning.Add(time.Hour))
	rows := queued()
	require.Len(t, rows, 1)
	assert.Equal(t, "summary:daily:2026-08-15", rows[0].EventID)
	assert.Equal(t, "2026-08-15", rows[0].Payload["date"])
	assert.EqualValues(t, 20000, rows[0].Payload["revenue_cents"])
	assert.EqualValues(t, 1, rows[0].Payload["order_count"])
	assert.EqualValues(t, 4, rows[0].Payload["payment_count"])
	assert.EqualValues(t, 2, rows[0].Payload["reservation_count"])
	assert.Equal(t, "EUR", rows[0].Payload["currency"])

	rs.enqueueTelegramDailySummaries(morning.AddDate(0, 0, 1))
	require.Len(t, queued(), 2, "one a day")
}

// The minute pass must stay cheap once the summaries of the day are queued.
func BenchmarkEnqueueTelegramDailySummariesIdle(b *testing.B) {
	db, business := setupPluginNotificationOutboxTestDB(b)
	require.NoError(b, db.GetGorm().AutoMigrate(&database.Plugin{}, &database.BusinessPlugin{}))
	require.NoError(b, db.GetGorm().Model(business).Update("created_at", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).Error)
	plugin := database.Plugin{Name: "telegram", DisplayName: "Telegram", Category: "notifications", IsActive: true}
	require.NoError(b, db.GetGorm().Create(&plugin).Error)
	require.NoError(b, db.GetGorm().Create(&database.BusinessPlugin{BusinessID: business.ID, PluginID: plugin.ID, IsEnabled: true,
		Config: `{"is_connected":true,"chat_id":"42","notifications":{"daily_summary":true}}`}).Error)
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
	_, err := EnqueueTelegramDailySummary(PluginDailySummary{BusinessID: business.ID, Date: time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC), GeneratedAt: now})
	require.NoError(b, err)
	rs := NewReportScheduler(db, nil, analytics.NewAnalyticsService(db))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rs.enqueueTelegramDailySummaries(now)
	}
}
