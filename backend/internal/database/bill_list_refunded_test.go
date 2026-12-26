package database

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func seedRefundBills(tb testing.TB, count int) uint {
	tb.Helper()
	require.NoError(tb, db.AutoMigrate(&Payment{}, &AlternativePayment{}))
	biz := &Business{BusinessId: fmt.Sprintf("refunds-%d", time.Now().UnixNano()), Name: "Refunds", OwnerAddress: "0xRefunds"}
	require.NoError(tb, db.Create(biz).Error)
	for i := range count {
		bill := &Bill{BusinessID: biz.ID, BillNumber: fmt.Sprintf("PV-refund-%03d", i), Status: BillStatusPaid, Items: "[]"}
		card, cash, backInPart := PaymentStatusConfirmed, AltPaymentStatusConfirmed, int64(0)
		switch i % 10 {
		case 0:
			card = PaymentStatusRefunded
		case 1:
			cash = AltPaymentStatusRefunded
		case 2:
			// Refunded and being paid again: it is with the open bills.
			card, bill.Status = PaymentStatusRefunded, BillStatusOpen
		case 3:
			// Refunded at the payment provider: nothing is left of 20.00.
			card, bill.TotalAmount = PaymentStatusReversed, 2000
		case 4:
			// The first payment failed and another one paid the bill.
			card, bill.TotalAmount, bill.PaidAmount = PaymentStatusReversed, 2000, 2000
		case 5:
			// 5.00 of 20.00 refunded at the payment provider: still confirmed.
			bill.TotalAmount, bill.PaidAmount, backInPart = 2000, 1500, 500
		}
		require.NoError(tb, db.Create(bill).Error)
		require.NoError(tb, db.Create(&Payment{BillID: bill.ID, TxHash: fmt.Sprintf("card-%d", i), Status: card, ProviderRefundedCents: backInPart}).Error)
		require.NoError(tb, db.Create(&AlternativePayment{BillID: bill.ID, PaymentMethod: PaymentMethodCash, Status: cash, IdempotencyKey: fmt.Sprintf("cash-%d", i)}).Error)
	}
	return biz.ID
}

func TestBillListRefundedFilter(t *testing.T) {
	setupOrderTestDB(t)
	bizID := seedRefundBills(t, 10)
	recorder := &orderListSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	db.Logger = recorder

	result, err := GetBillListRowsByBusinessIDFilteredPaginated(
		bizID, BillListFilters{Status: BillListRefunded}, PaginationParams{Page: 1, PageSize: 20},
	)
	require.NoError(t, err)
	numbers := []string{}
	for _, row := range result.Data {
		numbers = append(numbers, row.BillNumber)
	}
	require.ElementsMatch(t, []string{"PV-refund-000", "PV-refund-001", "PV-refund-003", "PV-refund-005"}, numbers)
	require.EqualValues(t, 4, result.Total)

	// The count and the page, no read of payments for each bill.
	selects := 0
	for _, stmt := range recorder.statements {
		if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(stmt)), "SELECT") {
			selects++
		}
	}
	require.Equal(t, 2, selects, recorder.statements)
}

// refundedBillsPostgres has a venue with 20,000 paid bills. One in 200 was
// refunded in part at the payment provider.
func refundedBillsPostgres(tb testing.TB) uint {
	tb.Helper()
	pg := startGenesisPostgres(tb)
	previous := db
	SetTestDB(pg.DB)
	tb.Cleanup(func() { SetTestDB(previous) })
	bizID := seedGenesisBusiness(tb, pg.DB, "refunded-bills")
	for _, statement := range []string{
		`INSERT INTO bills (business_id, bill_number, status, items, total_amount, paid_amount, settlement_addr, tipping_addr, created_at, updated_at)
			SELECT @biz, 'BILL-' || n, 'paid', '[]', 2000, 2000, '', '', now() - n * interval '1 minute', now() FROM generate_series(1, 20000) n`,
		`INSERT INTO payments (bill_id, payer_addr, amount, tx_hash, status, created_at, updated_at, provider_refunded_cents)
			SELECT id, 'guest', 2000, 'card-' || id, 'confirmed', created_at, created_at, CASE WHEN id % 200 = 0 THEN 500 ELSE 0 END FROM bills`,
		`ANALYZE bills`, `ANALYZE payments`, `ANALYZE alternative_payments`,
	} {
		require.NoError(tb, pg.DB.Exec(strings.ReplaceAll(statement, "@biz", fmt.Sprint(bizID))).Error)
	}
	return bizID
}

// The filter starts from the refunded payments. It never reads every payment.
func TestBillListRefundedFilterAccessShape_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs PostgreSQL")
	}
	bizID := refundedBillsPostgres(t)
	query := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var ids []uint
		return applyBillStatusFilter(tx.Model(&Bill{}).Where("bills.business_id = ?", bizID), BillListRefunded).Pluck("bills.id", &ids)
	})
	var ids []uint
	require.NoError(t, db.Raw(query).Scan(&ids).Error)
	require.Len(t, ids, 100)
	var plan []string
	explain := "EXPLAIN " + query
	require.NoError(t, db.Raw(explain).Scan(&plan).Error)
	text := strings.Join(plan, "\n")
	require.Contains(t, text, "idx_payments_provider_refunded", text)
	require.NotContains(t, text, "Seq Scan on payments", text)
}

func BenchmarkBillListRefundedPostgres(b *testing.B) {
	bizID := refundedBillsPostgres(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := GetBillListRowsByBusinessIDFilteredPaginated(
			bizID, BillListFilters{Status: BillListRefunded}, PaginationParams{Page: 1, PageSize: 50},
		); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGetBillListRowsByStatusSQLite(b *testing.B) {
	setupBillListBenchDB(b)
	bizID := seedRefundBills(b, 500)
	for _, status := range []string{"paid", BillListRefunded} {
		b.Run(status, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, err := GetBillListRowsByBusinessIDFilteredPaginated(
					bizID, BillListFilters{Status: status}, PaginationParams{Page: 1, PageSize: 50},
				); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
