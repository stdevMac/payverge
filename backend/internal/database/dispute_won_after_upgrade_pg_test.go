//go:build integration_postgres

package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A dispute from before the upgrade has no dated row. When it is won, the money
// counts once, on the day of the win.
func TestDisputeWonAfterUpgradeCountsOnce_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	report := func(from, to time.Time) int64 {
		summary, err := GetRecognizedPaymentSummary(businessID, from, to)
		require.NoError(t, err)
		events, err := GetRecognizedPaymentEvents(businessID, from, to)
		require.NoError(t, err)
		var sum int64
		for _, event := range events {
			sum += event.AmountCents + event.TipCents
		}
		require.Equal(t, summary.TotalRevenueCents+summary.TotalTipCents, sum, "summary and list agree")
		return sum
	}
	now := time.Now()
	from, today, to := now.AddDate(0, 0, -3), now.Add(-time.Hour), now.Add(time.Hour)
	forget := func(hash string) { // as 1.3.1 left it
		require.NoError(t, db.Where("payment_id = ?", cardPaymentID(t, hash)).Delete(&PaymentAdjustment{}).Error)
	}
	set := func(hash string, cents int64) {
		_, err := SetPluginDisputedCents(hash, cents)
		require.NoError(t, err)
	}
	steps := []struct {
		name string
		run  func(hash string, bill *Bill)
		paid int64
		// today is what the reports show on the day of the win.
		today int64
	}{
		{"part of it", func(hash string, _ *Bill) { set(hash, 4000); forget(hash); set(hash, 0) }, 11000, 4000},
		{"all of it", func(hash string, _ *Bill) { set(hash, 11000); forget(hash); set(hash, 0) }, 11000, 11000},
		{"won in part", func(hash string, _ *Bill) { set(hash, 11000); forget(hash); set(hash, 3000) }, 8000, 8000},
		{"raised after the upgrade", func(hash string, _ *Bill) { set(hash, 4000); forget(hash); set(hash, 7000); set(hash, 0) }, 11000, 4000},
		{"after a refund at the provider", func(hash string, _ *Bill) {
			_, err := ApplyPluginRefundCumulative(hash, 2000)
			require.NoError(t, err)
			set(hash, 4000)
			forget(hash)
			set(hash, 0)
		}, 9000, 4000},
		{"the rest refunded by staff", func(hash string, bill *Bill) {
			set(hash, 4000)
			forget(hash)
			_, _, err := RefundBillPayment(bill.ID, cardPaymentID(t, hash), "staff", "cold")
			require.NoError(t, err)
			set(hash, 0)
		}, 4000, -3000},
		{"all of it after the upgrade", func(hash string, _ *Bill) { set(hash, 11000); set(hash, 0) }, 11000, 0},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			before, beforeToday := report(from, to), report(today, to)
			hash := "plugin_won " + step.name
			bill := paidCardBill(t, businessID, hash, 1000)
			step.run(hash, bill)
			var after Bill
			require.NoError(t, db.First(&after, bill.ID).Error)
			require.Equal(t, step.paid, after.PaidAmount+after.TipAmount)
			require.Equal(t, step.paid, report(from, to)-before, "the reports of the whole time")
			require.Equal(t, step.today, report(today, to)-beforeToday, "the reports of today")
		})
	}
}

// BenchmarkPaymentSummary_Postgres sums a month of 40000 payments, 400 of them
// with a dispute that was won.
func BenchmarkPaymentSummary_Postgres(b *testing.B) {
	pg := startGenesisPostgres(b)
	prev := db
	SetTestDB(pg.DB)
	b.Cleanup(func() { SetTestDB(prev) })
	businessID := seedGenesisBusiness(b, pg.DB, "payment-summary")
	require.NoError(b, db.Exec(`INSERT INTO bills (business_id, bill_number, public_token, settlement_addr, tipping_addr, status, total_amount, paid_amount, created_at, updated_at)
		SELECT ?, 'S' || n, 'token' || n, '', '', 'paid', 1000, 1000, now(), now() FROM generate_series(1, 40000) n`, businessID).Error)
	require.NoError(b, db.Exec(`INSERT INTO payments (bill_id, payer_addr, amount, tip_amount, tx_hash, status, payment_method, confirmed_at, created_at, updated_at)
		SELECT id, 'p', 1000, 0, 'plugin_' || id, 'confirmed', 'stripe', now() - interval '1 day', now(), now() FROM bills`).Error)
	require.NoError(b, db.Exec(`INSERT INTO payment_adjustments (business_id, bill_id, payment_id, kind, amount_cents, occurred_at)
		SELECT ?, bill_id, id, kind, sign * 1000, now() FROM payments, (VALUES ('dispute', -1), ('dispute_won', 1)) kinds(kind, sign) WHERE id % 100 = 0`, businessID).Error)
	require.NoError(b, db.Exec("VACUUM ANALYZE").Error)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		summary, err := GetRecognizedPaymentSummary(businessID, time.Now().AddDate(0, 0, -30), time.Now().Add(time.Hour))
		require.NoError(b, err)
		require.EqualValues(b, 40000*1000, summary.TotalRevenueCents)
	}
}
