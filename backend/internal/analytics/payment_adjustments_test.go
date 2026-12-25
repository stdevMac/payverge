package analytics

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// adjustmentWorld applies provider refunds and disputes through the ledger and
// moves each step to the day it is meant to happen on.
type adjustmentWorld struct {
	t        *testing.T
	db       *gorm.DB
	business *database.Business
	sales    int
}

func adjustmentDay(day int) time.Time { return time.Date(2026, 6, day, 12, 0, 0, 0, time.UTC) }

func (w *adjustmentWorld) sale(day int, amount, tip int64) *database.Payment {
	w.t.Helper()
	w.sales++
	at := adjustmentDay(day)
	bill := &database.Bill{BusinessID: w.business.ID, BillNumber: fmt.Sprintf("A-%d", w.sales), Status: database.BillStatusPaid,
		Items: "[]", Subtotal: amount, TotalAmount: amount, PaidAmount: amount, TipAmount: tip,
		ClosedAt: &at, SettledAt: &at, CreatedAt: at, UpdatedAt: at}
	require.NoError(w.t, w.db.Create(bill).Error)
	payment := &database.Payment{BillID: bill.ID, PayerAddr: "plugin", Amount: amount, TipAmount: tip,
		TxHash: fmt.Sprintf("plugin_adj_%d", w.sales), Status: database.PaymentStatusConfirmed, PaymentMethod: "stripe",
		ConfirmedAt: &at, CreatedAt: at, UpdatedAt: at}
	require.NoError(w.t, w.db.Create(payment).Error)
	return payment
}

// on runs step and dates everything it recorded on day.
func (w *adjustmentWorld) on(day int, payment *database.Payment, step func() error) {
	w.t.Helper()
	var last uint
	require.NoError(w.t, w.db.Raw("SELECT COALESCE(MAX(id), 0) FROM payment_adjustments").Scan(&last).Error)
	var before, after database.Payment
	require.NoError(w.t, w.db.First(&before, payment.ID).Error)
	require.NoError(w.t, step())
	require.NoError(w.t, w.db.First(&after, payment.ID).Error)
	recent := time.Now().Add(-time.Hour).UTC()
	require.NoError(w.t, w.db.Exec("UPDATE payment_adjustments SET occurred_at = ? WHERE id > ? AND occurred_at > ?", adjustmentDay(day), last, recent).Error)
	if before.ReversedAt == nil && after.ReversedAt != nil {
		require.NoError(w.t, w.db.Exec("UPDATE payments SET reversed_at = ? WHERE id = ?", adjustmentDay(day), payment.ID).Error)
	}
}

type adjustmentDayTotals struct {
	revenue, tips int64
	transactions  int
	bills         int
}

// requireDays compares every report with want, day by day and in total. Days not
// in want must be empty.
func (w *adjustmentWorld) requireDays(want map[int]adjustmentDayTotals) {
	w.t.Helper()
	t := w.t
	service := NewAnalyticsService(database.GetDBWrapper())
	from, to := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	series, err := service.GetDailySeries(w.business.ID, from, to)
	require.NoError(t, err)
	require.Len(t, series.Buckets, 10)

	var revenue, tips, transactions int64
	for day := 1; day <= 10; day++ {
		expected := want[day]
		revenue, tips, transactions = revenue+expected.revenue, tips+expected.tips, transactions+int64(expected.transactions)
		start := time.Date(2026, 6, day, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 0, 1)
		name := start.Format("2006-01-02")

		bucket := series.Buckets[day-1]
		require.Equal(t, expected, adjustmentDayTotals{dollarsToCents(bucket.Revenue), dollarsToCents(bucket.Tips), bucket.Transactions, bucket.Bills}, "daily series %s", name)

		window, err := service.GetPaymentWindowSummary(w.business.ID, start, end)
		require.NoError(t, err)
		require.Equal(t, expected, adjustmentDayTotals{dollarsToCents(window.TotalRevenue), dollarsToCents(window.TotalTips), window.TransactionCount, window.BillCount}, "window %s", name)

		sales, err := service.GetDailySales(w.business.ID, start)
		require.NoError(t, err)
		require.Equal(t, expected, adjustmentDayTotals{dollarsToCents(sales.TotalRevenue), dollarsToCents(sales.TotalTips), sales.TransactionCount, sales.BillCount}, "daily sales %s", name)

		report, err := service.GetPeriodReportRange(w.business.ID, "custom", &start, &end, time.UTC)
		require.NoError(t, err)
		require.Equal(t, expected.revenue, dollarsToCents(report.TotalRevenue), "period report %s", name)
		require.Equal(t, expected.transactions, report.TransactionCount, "period report %s", name)

		events, err := database.GetRecognizedPaymentEvents(w.business.ID, start, end)
		require.NoError(t, err)
		fromEvents := database.SummarizeRecognizedPaymentEvents(events)
		fromSQL, err := database.GetRecognizedPaymentSummary(w.business.ID, start, end)
		require.NoError(t, err)
		require.Equal(t, fromEvents, fromSQL, "ledger %s", name)
		require.Equal(t, expected.revenue, fromSQL.TotalRevenueCents, "ledger %s", name)
		require.Equal(t, expected.tips, fromSQL.TotalTipCents, "ledger %s", name)
		require.EqualValues(t, expected.transactions, fromSQL.PositiveEventCount, "ledger %s", name)
	}

	months, err := database.GetRecognizedPaymentMonthlySummaryForAllBusinesses(from, to)
	require.NoError(t, err)
	june := months["2026-06"]
	require.Equal(t, revenue, june.TotalRevenueCents)
	require.Equal(t, tips, june.TotalTipCents)
	require.Equal(t, transactions, june.PositiveEventCount)

	// What is left on the payments is what all days add up to.
	var left struct{ Amount, Tip int64 }
	require.NoError(t, w.db.Raw(`SELECT CAST(COALESCE(SUM(amount), 0) AS BIGINT) AS amount, CAST(COALESCE(SUM(tip_amount), 0) AS BIGINT) AS tip
		FROM payments WHERE status = 'confirmed'`).Scan(&left).Error)
	require.Equal(t, left.Amount, revenue)
	require.Equal(t, left.Tip, tips)
}

func dollarsToCents(amount float64) int64 {
	if amount < 0 {
		return int64(amount*100 - 0.5)
	}
	return int64(amount*100 + 0.5)
}

func forEachAdjustmentWorld(t *testing.T, run func(t *testing.T, w *adjustmentWorld)) {
	start := func(t *testing.T, gdb *gorm.DB) *adjustmentWorld {
		previous := database.GetDB()
		database.SetTestDB(gdb)
		t.Cleanup(func() { database.SetTestDB(previous) })
		business := &database.Business{Name: "Adjusted", OwnerAddress: "0xadjusted"}
		require.NoError(t, gdb.Create(business).Error)
		return &adjustmentWorld{t: t, db: gdb, business: business}
	}
	t.Run("sqlite", func(t *testing.T) {
		gdb, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
		require.NoError(t, err)
		require.NoError(t, gdb.AutoMigrate(&database.Business{}, &database.Bill{}, &database.Payment{}, &database.PaymentAdjustment{},
			&database.AlternativePayment{}, &database.BillSplitShare{}, &database.BillHistoryEvent{}, &database.BusinessRevenueAggregate{},
			&database.Order{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}))
		// AutoMigrate cannot: the id defaults to a Postgres function.
		require.NoError(t, gdb.Exec(`CREATE TABLE bill_items (id TEXT PRIMARY KEY, bill_id INTEGER, order_id INTEGER, menu_item_id TEXT,
			name TEXT, price REAL, quantity INTEGER, options TEXT, item_type TEXT, bundle_id INTEGER, parent_bundle_id INTEGER,
			source_offer_id INTEGER, discount_terms TEXT, subtotal REAL, created_at DATETIME)`).Error)
		run(t, start(t, gdb))
	})
	t.Run("postgres", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping Postgres test in -short")
		}
		ctx := context.Background()
		pg, err := testperf.StartIsolatedPostgres(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { _ = pg.Terminate(ctx) })
		require.NoError(t, database.BootstrapGenesisSchema(pg.DB))
		run(t, start(t, pg.DB))
	})
}

func refundedInTotal(payment *database.Payment, cents int64) func() error {
	return func() error { _, err := database.ApplyPluginRefundCumulative(payment.TxHash, cents); return err }
}

func disputed(payment *database.Payment, cents int64) func() error {
	return func() error { _, err := database.SetPluginDisputedCents(payment.TxHash, cents); return err }
}

func TestProviderRefundInStepsKeepsTheDayOfTheSale(t *testing.T) {
	forEachAdjustmentWorld(t, func(t *testing.T, w *adjustmentWorld) {
		payment := w.sale(1, 10000, 1000)
		w.sale(5, 2000, 0)
		sold := adjustmentDayTotals{10000, 1000, 1, 1}
		other := adjustmentDayTotals{2000, 0, 1, 1}
		w.requireDays(map[int]adjustmentDayTotals{1: sold, 5: other})

		w.on(5, payment, refundedInTotal(payment, 3000))
		want := map[int]adjustmentDayTotals{1: sold, 5: {-1000, 0, 1, 1}}
		w.requireDays(want)
		w.on(6, payment, refundedInTotal(payment, 3000)) // the provider repeats itself
		w.requireDays(want)

		// The rest goes back too: the payment ends at 0, both days stay.
		w.on(7, payment, refundedInTotal(payment, 11000))
		want[7] = adjustmentDayTotals{-7000, -1000, 0, 0}
		w.requireDays(want)
	})
}

func TestProviderRefundWithoutTotalKeepsTheDayOfTheSale(t *testing.T) {
	forEachAdjustmentWorld(t, func(t *testing.T, w *adjustmentWorld) {
		payment := w.sale(1, 10000, 1000)
		w.on(3, payment, func() error { return database.PartialReversePluginPayment(payment.TxHash, 4000) })
		w.on(4, payment, func() error { return database.ReversePluginPayment(payment.TxHash) })
		w.requireDays(map[int]adjustmentDayTotals{1: {10000, 1000, 1, 1}, 3: {-4000, 0, 0, 0}, 4: {-6000, -1000, 0, 0}})
	})
}

func TestDisputeAndItsReturnCountOnTheirOwnDays(t *testing.T) {
	forEachAdjustmentWorld(t, func(t *testing.T, w *adjustmentWorld) {
		payment := w.sale(1, 10000, 1000)
		w.on(3, payment, disputed(payment, 11000))
		want := map[int]adjustmentDayTotals{1: {10000, 1000, 1, 1}, 3: {-10000, -1000, 0, 0}}
		w.requireDays(want)
		w.on(8, payment, disputed(payment, 0))
		// Money that comes back is neither a new payment nor a new bill.
		want[8] = adjustmentDayTotals{10000, 1000, 0, 0}
		w.requireDays(want)
	})
}

// Staff refunded what a dispute had left, then the venue won the dispute. The
// refund keeps its day, and the provider's total for it changes nothing more.
func TestDisputeWonAfterStaffRefundKeepsEveryDay(t *testing.T) {
	forEachAdjustmentWorld(t, func(t *testing.T, w *adjustmentWorld) {
		payment := w.sale(1, 10000, 1000)
		w.on(3, payment, disputed(payment, 4000))
		w.on(4, payment, func() error {
			_, _, err := database.RefundBillPayment(payment.BillID, payment.ID, "owner", "guest left")
			return err
		})
		want := map[int]adjustmentDayTotals{1: {10000, 1000, 1, 1}, 3: {-4000, 0, 0, 0}, 4: {-6000, -1000, 0, 0}}
		w.requireDays(want)
		w.on(8, payment, disputed(payment, 0))
		want[8] = adjustmentDayTotals{4000, 0, 0, 0}
		w.requireDays(want)
		w.on(9, payment, refundedInTotal(payment, 7000))
		w.requireDays(want)
	})
}

// Refunds and disputes from before payment_adjustments have no date. They stay
// on the day of the sale, also when such a dispute is won later.
func TestAdjustmentsFromBeforeTheUpgradeStayOnTheSaleDay(t *testing.T) {
	forEachAdjustmentWorld(t, func(t *testing.T, w *adjustmentWorld) {
		payment := w.sale(1, 10000, 0)
		w.on(3, payment, refundedInTotal(payment, 1000))
		w.on(3, payment, disputed(payment, 4000))
		require.NoError(t, w.db.Exec("DELETE FROM payment_adjustments").Error)
		w.requireDays(map[int]adjustmentDayTotals{1: {5000, 0, 1, 1}})
		w.on(8, payment, disputed(payment, 0))
		w.requireDays(map[int]adjustmentDayTotals{1: {5000, 0, 1, 1}, 8: {4000, 0, 0, 0}})
	})
}

func TestRefundInProgressKeepsTheSale(t *testing.T) {
	forEachAdjustmentWorld(t, func(t *testing.T, w *adjustmentWorld) {
		w.sale(1, 5000, 500)
		payment := w.sale(1, 10000, 1000)
		// A second payment on the bill keeps it out of the fallback for bills
		// without payments.
		require.NoError(t, w.db.Model(&database.Payment{}).Where("id = ?", payment.ID).
			Update("bill_id", payment.BillID-1).Error)
		want := map[int]adjustmentDayTotals{1: {15000, 1500, 2, 1}}
		require.NoError(t, w.db.Exec("UPDATE bills SET paid_amount = 0, status = 'open' WHERE id = ?", payment.BillID).Error)
		_, err := database.MarkPaymentRefundPending(payment.BillID-1, payment.ID)
		require.NoError(t, err)
		require.NoError(t, w.db.Exec("UPDATE payments SET updated_at = ? WHERE id = ?", adjustmentDay(4), payment.ID).Error)
		service := NewAnalyticsService(database.GetDBWrapper())
		window, err := service.GetPaymentWindowSummary(w.business.ID, adjustmentDay(1).Add(-time.Hour), adjustmentDay(10))
		require.NoError(t, err)
		require.Equal(t, want[1], adjustmentDayTotals{dollarsToCents(window.TotalRevenue), dollarsToCents(window.TotalTips), window.TransactionCount, window.BillCount})
		summary, err := database.GetRecognizedPaymentSummary(w.business.ID, adjustmentDay(1).Add(-time.Hour), adjustmentDay(10))
		require.NoError(t, err)
		require.EqualValues(t, 15000, summary.TotalRevenueCents)
		require.Zero(t, summary.ReversalEventCount)
	})
}
