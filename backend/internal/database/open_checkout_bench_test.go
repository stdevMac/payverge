package database

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// BenchmarkStartPaymentNextToOpenCheckout starts a payment at the counter and a
// split hold on a bill with an open provider checkout and 20 settled payments.
func BenchmarkStartPaymentNextToOpenCheckout(b *testing.B) {
	pg := startGenesisPostgres(b)
	gdb := pg.DB
	previous := db
	SetTestDB(gdb)
	b.Cleanup(func() { SetTestDB(previous) })
	seedGenesisBusiness(b, gdb, "open-checkout-bench")
	bill := Bill{BusinessID: 1, BillNumber: "OPEN-CHECKOUT", Status: BillStatusOpen, Items: "[]", TotalAmount: 100_000}
	require.NoError(b, gdb.Create(&bill).Error)
	for i := 0; i <= 20; i++ {
		row := AlternativePayment{
			BillID: bill.ID, ParticipantAddr: fmt.Sprintf("pi_%d", i), ParticipantName: "stripe", Amount: 100, BillAmountCents: 100,
			PaymentMethod: "stripe", Status: AltPaymentStatusConfirmed,
		}
		if i == 0 {
			row.Status = AltPaymentStatusPending
		}
		require.NoError(b, gdb.Create(&row).Error)
	}
	service := NewAlternativePaymentService()

	b.Run("counter_request", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			key := fmt.Sprintf("%064x", i+1)
			created, _, err := service.CreatePendingRequest(&AlternativePayment{
				BillID: bill.ID, ParticipantAddr: "guest", Amount: 500, PaymentMethod: PaymentMethodCash,
				IdempotencyKeyHash: key, PayloadHash: key,
			}, time.Now(), "", 0, nil)
			b.StopTimer()
			require.NoError(b, err)
			require.NoError(b, gdb.Delete(created).Error)
			b.StartTimer()
		}
	})
	b.Run("split_hold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
				BillID: bill.ID, GuestSessionID: "ben", Mode: BillSplitModeCustom, AmountCents: 500,
			})
			b.StopTimer()
			require.NoError(b, err)
			require.NoError(b, gdb.Delete(share).Error)
			b.StartTimer()
		}
	})
}
