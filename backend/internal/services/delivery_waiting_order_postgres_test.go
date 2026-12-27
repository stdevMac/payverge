//go:build integration_postgres

package services

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Staff decide about the waiting order while the delivery on its partly paid bill
// is called off. Whichever comes first, the order can be accepted and the bill
// ends the same.
func TestWaitingOrderDecidedWhileTheDeliveryIsCalledOff_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	service := NewDeliveryService(db, nil)
	for round := range 40 {
		atTable, accept := round%2 == 0, round%4 < 2
		w := &waitingOrderBill{svc: service, bill: database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen}}
		if atTable {
			w.bill.TableID = v.table(t).ID
		}
		require.NoError(t, database.CreateBill(&w.bill, nil))
		sent := w.addWaiting(t, 29)
		w.waiting = w.addWaiting(t, 58)
		w.delivery = w.deliver(t, sent, 10)
		require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
			Updates(map[string]any{"paid_amount": 200, "status": database.BillStatusPartial}).Error)

		decision := database.OrderStatusOrderCancelled
		if accept {
			decision = database.OrderStatusApproved
		}
		errs := make(chan error, 2)
		go func() { errs <- service.CancelDeliveryOrder(w.delivery.ID, "closed", "owner") }()
		go func() { errs <- database.UpdateOrderStatus(w.waiting.ID, decision, "owner", "") }()
		name := fmt.Sprintf("round %d, table %t, accept %t", round, atTable, accept)
		require.NoError(t, <-errs, name)
		require.NoError(t, <-errs, name)

		bill := loadTestBill(t, db, w.bill.ID)
		var asked int64
		require.NoError(t, db.Model(&database.OperationalAlert{}).
			Where("status = ? AND (metadata->>'bill_id')::bigint = ?", database.OperationalAlertStatusOpen, w.bill.ID).Count(&asked).Error)
		if accept {
			require.Equal(t, database.BillStatusPartial, bill.Status, name)
			require.EqualValues(t, 5800, bill.Subtotal, name)
			require.Zero(t, asked, name)
			continue
		}
		require.EqualValues(t, 1, asked, name)
		if atTable || bill.TotalAmount == 0 {
			require.Equal(t, database.BillStatusPaid, bill.Status, name)
			require.Zero(t, bill.TotalAmount, name)
			continue
		}
		// The order went first, so nothing was left on the delivery's own bill: it
		// stays as it is, for the refund.
		require.Equal(t, database.BillStatusPartial, bill.Status, name)
		require.EqualValues(t, 1000, bill.TotalAmount, name)
	}
}
