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
// date its service day started, in the email and in Telegram.
func TestReportsCountBillsOfTheServiceDay(t *testing.T) {
	db, business := setupPluginNotificationOutboxTestDB(t)
	require.NoError(t, db.GetGorm().AutoMigrate(&database.Bill{}, &database.Payment{}, &database.AlternativePayment{}, &database.Order{}))
	require.NoError(t, db.GetGorm().Exec("CREATE TABLE bill_items (id TEXT, bill_id INTEGER, menu_item_id TEXT, name TEXT, price REAL, quantity INTEGER, item_type TEXT, parent_bundle_id INTEGER, subtotal REAL)").Error)
	loc, err := time.LoadLocation("Europe/Madrid")
	require.NoError(t, err)
	require.NoError(t, db.GetGorm().Model(business).Updates(map[string]any{
		"timezone": loc.String(), "service_day_start_minute": 240, "email": "owner@example.test",
		"default_language": "en", "display_currency": "EUR",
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

	var telegram database.PluginNotificationDelivery
	require.NoError(t, db.GetGorm().First(&telegram).Error)
	assert.Equal(t, "2026-08-15", telegram.Payload["date"])
	assert.EqualValues(t, 1, telegram.Payload["order_count"])
	assert.EqualValues(t, 4, telegram.Payload["payment_count"])
}
