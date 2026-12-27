package analytics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A bar with a 04:00 cutoff: every analytics read must file a sale before 04:00
// under the day before, also when that crosses a week or a month.
func TestAnalyticsPeriodsFollowServiceDay(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	createAnalyticsBillItemsTable(t, db)
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	business := createAnalyticsBusiness(t, db, "Late Bar")
	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, loc).UTC()
	}
	mkPaidBill(t, db, business.ID, "MAY-LATE", 100, 10, at(6, 1, 1, 30)) // still Sunday 31 May
	mkPaidBill(t, db, business.ID, "MON", 2000, 200, at(6, 1, 22, 0))    // Monday 1 June
	mkPaidBill(t, db, business.ID, "MON-LATE", 3000, 300, at(6, 2, 1, 30))
	mkPaidBill(t, db, business.ID, "TUE", 40000, 4000, at(6, 2, 12, 0))

	service := NewAnalyticsService(db).WithClock(func() time.Time { return at(6, 2, 13, 0) }).WithServiceDay(240)

	for period, want := range map[string]float64{
		"today": 400, "yesterday": 50, "week": 450, "month": 450, "7d": 451,
	} {
		report, err := service.GetPeriodReport(business.ID, period, loc)
		require.NoError(t, err)
		require.InDelta(t, want, report.TotalRevenue, 0.001, period)
		summary, err := service.GetPaymentPeriodSummary(business.ID, period, loc)
		require.NoError(t, err)
		require.InDelta(t, want, summary.TotalRevenue, 0.001, period)
		tips, err := service.GetTipAnalytics(business.ID, period, loc)
		require.NoError(t, err)
		require.InDelta(t, want/10, tips.TotalTips, 0.001, period)
	}

	daily, err := service.GetDailySales(business.ID, time.Date(2026, 6, 1, 0, 0, 0, 0, loc))
	require.NoError(t, err)
	require.InDelta(t, 50, daily.TotalRevenue, 0.001)

	series, err := service.GetDailySeries(business.ID, time.Date(2026, 5, 31, 0, 0, 0, 0, loc), time.Date(2026, 6, 2, 0, 0, 0, 0, loc))
	require.NoError(t, err)
	require.Len(t, series.Buckets, 3)
	for i, want := range []DailyBucket{{Date: "2026-05-31", Revenue: 1}, {Date: "2026-06-01", Revenue: 50}, {Date: "2026-06-02", Revenue: 400}} {
		require.Equal(t, want.Date, series.Buckets[i].Date)
		require.InDelta(t, want.Revenue, series.Buckets[i].Revenue, 0.001, want.Date)
	}

	// Without a cutoff nothing changes, and scoping one copy leaves the shared
	// service alone.
	require.Zero(t, NewAnalyticsService(db).ServiceDayStartMinute())
	shared := NewAnalyticsService(db).WithClock(func() time.Time { return at(6, 2, 13, 0) })
	_ = shared.WithServiceDay(240)
	report, err := shared.GetPeriodReport(business.ID, "yesterday", loc)
	require.NoError(t, err)
	require.InDelta(t, 21, report.TotalRevenue, 0.001)
}

// The first hours after midnight still belong to the running service day.
func TestAnalyticsTodayBeforeCutoffIsPreviousDate(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	business := createAnalyticsBusiness(t, db, "After Midnight Bar")
	mkPaidBill(t, db, business.ID, "EVENING", 1000, 0, time.Date(2026, 5, 31, 22, 0, 0, 0, time.UTC))
	service := NewAnalyticsService(db).WithClock(func() time.Time {
		return time.Date(2026, 6, 1, 1, 0, 0, 0, time.UTC)
	}).WithServiceDay(240)
	for _, period := range []string{"today", "month", "week"} {
		report, err := service.GetPeriodReport(business.ID, period, time.UTC)
		require.NoError(t, err)
		require.InDelta(t, 10, report.TotalRevenue, 0.001, period)
	}
}

func TestTodayGrowthComparesSameHoursYesterday(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	business := createAnalyticsBusiness(t, db, "Growth Today")
	noon := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	mkPaidBill(t, db, business.ID, "Y-MORNING", 20000, 0, noon.AddDate(0, 0, -1).Add(-time.Hour))
	mkPaidBill(t, db, business.ID, "Y-EVENING", 80000, 0, noon.AddDate(0, 0, -1).Add(8*time.Hour))
	mkPaidBill(t, db, business.ID, "T-MORNING", 20000, 0, noon.Add(-time.Hour))

	report, err := NewAnalyticsService(db).WithClock(func() time.Time { return noon }).GetPeriodReport(business.ID, "today", time.UTC)
	require.NoError(t, err)
	require.NotNil(t, report.GrowthRate)
	require.InDelta(t, 0, *report.GrowthRate, 0.001)
}

func TestTipComparisonDoesNotDependOnPeriod(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	business := createAnalyticsBusiness(t, db, "Tip Tile")
	// A Monday that is also the 1st: week and month both start today.
	now := time.Date(2026, 6, 1, 20, 0, 0, 0, time.UTC)
	mkPaidBill(t, db, business.ID, "TIP-Y", 100000, 10000, now.AddDate(0, 0, -1).Add(-time.Hour))
	mkPaidBill(t, db, business.ID, "TIP-Y-LATER", 100000, 7000, now.AddDate(0, 0, -1).Add(time.Hour))
	mkPaidBill(t, db, business.ID, "TIP-T", 100000, 9000, now.Add(-time.Hour))

	service := NewAnalyticsService(db).WithClock(func() time.Time { return now })
	for _, period := range []string{"today", "yesterday", "week", "month", "year"} {
		report, err := service.GetTipAnalytics(business.ID, period, time.UTC)
		require.NoError(t, err)
		require.InDelta(t, 90, report.DailyComparison.Today, 0.001, period)
		require.InDelta(t, 100, report.DailyComparison.Yesterday, 0.001, period)
		require.InDelta(t, -10, report.DailyComparison.ChangePercentage, 0.001, period)
	}
}

func TestPlaceholderPayersAreNotCustomers(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	business := createAnalyticsBusiness(t, db, "Card Venue")
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	payments := 3 + len(database.PlaceholderPayerAddrs)
	for i, payer := range append([]string{"0xrealguest", "Plugin", "guest_split_share:7"}, database.PlaceholderPayerAddrs...) {
		bill := createAnalyticsBill(t, db, business.ID, payer+string(rune('a'+i)), 1000, 1000, 100, database.BillStatusPaid, now, now)
		require.NoError(t, db.GetGorm().Create(&database.Payment{
			BillID: bill.ID, PayerAddr: payer, Amount: 1000, TipAmount: 100, TxHash: "tx" + payer + string(rune('a'+i)),
			Status: database.PaymentStatusConfirmed, PaymentMethod: "stripe", ConfirmedAt: &now, CreatedAt: now, UpdatedAt: now,
		}).Error)
	}
	service := NewAnalyticsService(db).WithClock(func() time.Time { return now.Add(time.Hour) })
	report, err := service.GetPeriodReport(business.ID, "today", time.UTC)
	require.NoError(t, err)
	require.Equal(t, payments, report.TransactionCount)
	require.Equal(t, 1, report.UniqueCustomers)
	summary, err := service.GetPaymentPeriodSummary(business.ID, "today", time.UTC)
	require.NoError(t, err)
	require.Equal(t, 1, summary.UniqueCustomers)
	tips, err := service.GetTipAnalytics(business.ID, "today", time.UTC)
	require.NoError(t, err)
	require.InDelta(t, float64(payments), tips.TotalTips, 0.001)
	require.Len(t, tips.TopTippers, 1)
	require.Equal(t, "0xrealguest", tips.TopTippers[0].PayerAddress)
}

// Cash and card payments keep a placeholder, a session or a provider order in
// participant_addr. Only a wallet names a guest.
func TestAnonymousCashAndCardGuestsAreNotCustomers(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	business := createAnalyticsBusiness(t, db, "Cash Venue")
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	const wallet = "0x52908400098527886E0F7030069857D2E4169EE7"
	payers := append([]string{wallet, "guest_split_share:7", "b1946ac9-session", "ORD01KXYZ", ""}, database.PlaceholderPayerAddrs...)
	for i, payer := range payers {
		bill := createAnalyticsBill(t, db, business.ID, "ALT-"+string(rune('a'+i)), 1000, 1000, 100, database.BillStatusPaid, now, now)
		require.NoError(t, db.GetGorm().Create(&database.AlternativePayment{
			BillID: bill.ID, ParticipantAddr: payer, Amount: 1000, TipAmountCents: 100,
			Status: database.AltPaymentStatusConfirmed, PaymentMethod: database.PaymentMethodCash,
			ConfirmedAt: &now, CreatedAt: now, UpdatedAt: now,
		}).Error)
	}
	service := NewAnalyticsService(db).WithClock(func() time.Time { return now.Add(time.Hour) })
	summary, err := service.GetPaymentPeriodSummary(business.ID, "today", time.UTC)
	require.NoError(t, err)
	require.EqualValues(t, len(payers), summary.TransactionCount)
	require.EqualValues(t, 1, summary.UniqueCustomers)
	report, err := service.GetPeriodReport(business.ID, "today", time.UTC)
	require.NoError(t, err)
	require.Equal(t, 1, report.UniqueCustomers)
}
