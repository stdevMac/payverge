package database

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// onlinePaymentsPostgres has a venue with 100,000 bills paid through a provider
// checkout and 10,000 attempts that were never paid, spread over ten weeks.
func onlinePaymentsPostgres(tb testing.TB) uint {
	tb.Helper()
	pg := startGenesisPostgres(tb)
	previous := db
	SetTestDB(pg.DB)
	tb.Cleanup(func() { SetTestDB(previous) })
	bizID := seedGenesisBusiness(tb, pg.DB, "online-payments")
	for _, statement := range []string{
		`INSERT INTO bills (business_id, bill_number, status, items, total_amount, paid_amount, settlement_addr, tipping_addr, created_at, updated_at)
			SELECT @biz, 'BILL-' || n, 'paid', '[]', 2000, 2000, '', '', now() - n * interval '1 minute', now() FROM generate_series(1, 100000) n`,
		`INSERT INTO payments (bill_id, payer_addr, amount, tx_hash, status, payment_method, created_at, updated_at)
			SELECT id, 'plugin', 2000, 'plugin_pi_' || id, 'confirmed', 'stripe', created_at, created_at FROM bills`,
		`INSERT INTO alternative_payments (bill_id, participant_addr, participant_name, amount, payment_method, status, created_at, updated_at)
			SELECT id, 'pi_' || id, 'stripe', 2000, 'stripe', 'confirmed', created_at, created_at FROM bills`,
		`INSERT INTO alternative_payments (bill_id, participant_addr, participant_name, amount, payment_method, status, created_at, updated_at)
			SELECT id, 'cs_' || id, 'stripe', 2000, 'stripe', 'failed', created_at, created_at FROM bills WHERE id % 10 = 0`,
		`ANALYZE bills`, `ANALYZE payments`, `ANALYZE alternative_payments`,
	} {
		require.NoError(tb, pg.DB.Exec(strings.ReplaceAll(statement, "@biz", fmt.Sprint(bizID))).Error)
	}
	return bizID
}

func paymentEventsOfADay(tx *gorm.DB, bizID uint) *gorm.DB {
	return PaymentEventsQuery(tx).Where("business_id = ? AND created_at >= ?", bizID, time.Now().Add(-24*time.Hour))
}

// The recorded payments are joined once, not looked up again for every attempt.
func TestPaymentEventsAccessShape_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs PostgreSQL")
	}
	bizID := onlinePaymentsPostgres(t)
	bySource := func(source string) (count int64) {
		require.NoError(t, paymentEventsOfADay(db, bizID).Where("source_table = ?", source).Count(&count).Error)
		return count
	}
	paid, attempts := bySource("payments"), bySource("alternative_payments")
	require.InDelta(t, 1440, paid, 2)
	require.InDelta(t, 144, attempts, 2, "only the attempts without a payment")

	query := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var ids []uint
		return paymentEventsOfADay(tx, bizID).Where("source_table = 'alternative_payments'").
			Order("created_at DESC").Limit(20).Pluck("id", &ids)
	})
	var plan []string
	explain := "EXPLAIN " + query
	require.NoError(t, db.Raw(explain).Scan(&plan).Error)
	require.Contains(t, strings.Join(plan, "\n"), "Anti Join")
	require.NotContains(t, strings.Join(plan, "\n"), "SubPlan")
}

func BenchmarkPaymentEventsDayPostgres(b *testing.B) {
	bizID := onlinePaymentsPostgres(b)
	b.ReportAllocs()
	for b.Loop() {
		var total int64
		if err := paymentEventsOfADay(db, bizID).Count(&total).Error; err != nil {
			b.Fatal(err)
		}
		var ids []uint
		if err := paymentEventsOfADay(db, bizID).Order("created_at DESC, id DESC").Limit(20).Pluck("id", &ids).Error; err != nil {
			b.Fatal(err)
		}
	}
}
