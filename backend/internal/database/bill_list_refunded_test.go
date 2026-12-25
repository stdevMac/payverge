package database

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

func seedRefundBills(tb testing.TB, count int) uint {
	tb.Helper()
	require.NoError(tb, db.AutoMigrate(&Payment{}, &AlternativePayment{}))
	biz := &Business{BusinessId: fmt.Sprintf("refunds-%d", time.Now().UnixNano()), Name: "Refunds", OwnerAddress: "0xRefunds"}
	require.NoError(tb, db.Create(biz).Error)
	for i := range count {
		bill := &Bill{BusinessID: biz.ID, BillNumber: fmt.Sprintf("PV-refund-%03d", i), Status: BillStatusPaid, Items: "[]"}
		card, cash := PaymentStatusConfirmed, AltPaymentStatusConfirmed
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
		}
		require.NoError(tb, db.Create(bill).Error)
		require.NoError(tb, db.Create(&Payment{BillID: bill.ID, TxHash: fmt.Sprintf("card-%d", i), Status: card}).Error)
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
	require.ElementsMatch(t, []string{"PV-refund-000", "PV-refund-001", "PV-refund-003"}, numbers)
	require.EqualValues(t, 3, result.Total)

	// The count and the page, no read of payments for each bill.
	selects := 0
	for _, stmt := range recorder.statements {
		if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(stmt)), "SELECT") {
			selects++
		}
	}
	require.Equal(t, 2, selects, recorder.statements)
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
