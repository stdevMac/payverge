//go:build integration_postgres

package database

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// Several people press Refund on the same interrupted refund: exactly one of
// them takes it over, on the real schema and with real concurrent connections.
func TestTakeOverStalePaymentRefund_OneWinner_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	prev := db
	t.Cleanup(func() {
		SetTestDB(prev)
		_ = pg.Terminate(ctx)
	})
	require.NoError(t, BootstrapGenesisSchema(pg.DB))
	SetTestDB(pg.DB)

	business := &Business{Name: "Refunds", OwnerAddress: "0xrefund"}
	require.NoError(t, db.Create(business).Error)
	bill := &Bill{BusinessID: business.ID, BillNumber: "R-1", Status: BillStatusPaid, Items: "[]", TotalAmount: 2500, PaidAmount: 2500}
	require.NoError(t, db.Create(bill).Error)
	payment := &Payment{BillID: bill.ID, PayerAddr: "plugin", Amount: 2500, TxHash: "plugin_pg_refund", Status: PaymentStatusRefundPending, PaymentMethod: "stripe"}
	require.NoError(t, db.Create(payment).Error)

	_, err = TakeOverStalePaymentRefund(bill.ID, payment.ID)
	require.ErrorIs(t, err, ErrPaymentRefundInProgress, "a fresh claim is not up for grabs")
	require.NoError(t, db.Model(payment).UpdateColumn("updated_at", time.Now().Add(-time.Hour)).Error)

	pending, err := ListUnreportedInterruptedRefunds(ctx, time.Now().Add(-time.Minute), 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.NoError(t, db.Create(&OperationalAlert{
		BusinessID: business.ID, AlertType: OperationalAlertTypePaymentRefundReview, ResourceType: OperationalAlertResourceTypePayment,
		ResourceID: int64(payment.ID), Status: OperationalAlertStatusOpen, Priority: OperationalAlertPriorityHigh, Title: "t", LastEventAt: time.Now(),
	}).Error)
	pending, err = ListUnreportedInterruptedRefunds(ctx, time.Now().Add(-time.Minute), 10)
	require.NoError(t, err)
	require.Empty(t, pending, "already reported")

	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := TakeOverStalePaymentRefund(bill.ID, payment.ID); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, wins.Load())

	released, err := ReleaseStalePaymentRefund(payment.ID)
	require.NoError(t, err)
	require.False(t, released, "the winner holds a fresh claim")
	_, refunded, err := RefundBillPayment(bill.ID, payment.ID, "manager", "guest asked")
	require.NoError(t, err)
	require.Equal(t, PaymentStatusRefunded, refunded.Status)
}
