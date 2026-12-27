package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The guest's cancel raises the alert of the bill. The payment that landed beside
// it then finds the delivery called off, and must not raise a second one.
func TestPaymentBesideACancelRaisesOneAlert(t *testing.T) {
	w := newEmptyWaitingBill(t, false)
	first := w.addWaiting(t, 20)
	w.setStatus(t, first, database.OrderStatusApproved)
	w.deliver(t, first, 10)
	w.waiting = w.addWaiting(t, 5)
	w.payAllBut(t, 100)
	require.NoError(t, w.svc.db.Model(&first).Update("status", database.OrderStatusPending).Error)
	done, err := database.CancelPendingGuestOrder(&first, "", time.Now())
	require.NoError(t, err)
	require.True(t, done)
	w.is(t, database.BillStatusPartial, 0, 2900)

	require.NoError(t, w.svc.HandleDeliveryBillPaid(w.bill.ID))
	w.is(t, database.BillStatusPartial, 0, 2900)
}
