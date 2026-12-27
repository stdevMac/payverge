package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func (w *waitingOrderBill) setStatus(t *testing.T, order database.Order, status database.OrderStatus) {
	t.Helper()
	require.NoError(t, database.UpdateOrderStatus(order.ID, status, "owner", ""))
}

// linesOf counts the lines that an order still has on the bill.
func (w *waitingOrderBill) linesOf(t *testing.T, order database.Order) int64 {
	t.Helper()
	var lines int64
	require.NoError(t, w.svc.db.Model(&database.BillItem{}).Where("bill_id = ? AND order_id = ?", w.bill.ID, order.ID).Count(&lines).Error)
	return lines
}

func (w *waitingOrderBill) payAllBut(t *testing.T, left int64) {
	t.Helper()
	require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
		Updates(map[string]any{"paid_amount": loadTestBill(t, w.svc.db, w.bill.ID).TotalAmount - left, "status": database.BillStatusPartial}).Error)
}

func newEmptyWaitingBill(t *testing.T, atTable bool) *waitingOrderBill {
	t.Helper()
	svc, businessID := newTableCheckTestService(t)
	w := &waitingOrderBill{svc: svc, bill: database.Bill{BusinessID: businessID, Status: database.BillStatusOpen}}
	if atTable {
		w.bill.TableID = createTestTable(t, svc.db, businessID, "W", 4).ID
	}
	require.NoError(t, database.CreateBill(&w.bill, nil))
	return w
}

// A table paid all but 1.00 and the kitchen cancels two dishes while two orders
// wait. The second cancel finds more on the bill than its total. Its dish leaves
// the bill as well, or the orders that wait would be charged on top of it.
func TestCancelledDishesLeaveACoveredBillThatWaits(t *testing.T) {
	w := newEmptyWaitingBill(t, true)
	var accepted, waiting []database.Order
	for _, price := range []float64{10000, 12838, 19475} {
		order := w.addWaiting(t, price)
		w.setStatus(t, order, database.OrderStatusApproved)
		accepted = append(accepted, order)
	}
	for _, price := range []float64{3799, 10000} {
		waiting = append(waiting, w.addWaiting(t, price))
	}
	w.payAllBut(t, 100)

	w.setStatus(t, accepted[0], database.OrderStatusOrderCancelled)
	w.is(t, database.BillStatusPartial, 3231300, 999900)
	w.setStatus(t, accepted[1], database.OrderStatusOrderCancelled)
	require.Zero(t, w.linesOf(t, accepted[1]))
	w.is(t, database.BillStatusPartial, 1947500, 2283700)
	w.setStatus(t, waiting[0], database.OrderStatusApproved)
	w.is(t, database.BillStatusPartial, 2327400, 1903800)
	w.setStatus(t, waiting[1], database.OrderStatusApproved)
	w.is(t, database.BillStatusPaid, 3327400, 903800)
}

// The same with one order: calling off its delivery takes the fee off first, so
// what is paid covers the dishes that are left to take off.
func TestCancelledDeliveryOrderLeavesACoveredBillThatWaits(t *testing.T) {
	calledOff := map[string]func(t *testing.T, w *waitingOrderBill, order database.Order){
		"by the guest": func(t *testing.T, w *waitingOrderBill, order database.Order) {
			require.NoError(t, w.svc.db.Model(&order).Update("status", database.OrderStatusPending).Error)
			done, err := database.CancelPendingGuestOrder(&order, "", time.Now())
			require.NoError(t, err)
			require.True(t, done)
		},
		"by staff": func(t *testing.T, w *waitingOrderBill, _ database.Order) {
			require.NoError(t, w.svc.CancelDeliveryOrder(w.delivery.ID, "closed", "owner"))
		},
		"failed": func(t *testing.T, w *waitingOrderBill, _ database.Order) {
			require.NoError(t, w.svc.UpdateDeliveryStatus(w.delivery.ID, database.DeliveryStatusFailed, nil, "driver:1"))
		},
	}
	for name, run := range calledOff {
		for _, atTable := range []bool{true, false} {
			t.Run(name+map[bool]string{true: ", table", false: ", own bill"}[atTable], func(t *testing.T) {
				w := newEmptyWaitingBill(t, atTable)
				first := w.addWaiting(t, 25676)
				w.setStatus(t, first, database.OrderStatusApproved)
				w.delivery = w.deliver(t, first, 1000)
				w.waiting = w.addWaiting(t, 3799)
				w.payAllBut(t, 100)

				run(t, w, first)
				require.Zero(t, w.linesOf(t, first))
				w.is(t, database.BillStatusPartial, 0, 2667500)
				w.setStatus(t, w.waiting, database.OrderStatusApproved)
				w.is(t, database.BillStatusPaid, 379900, 2287600)
			})
		}
	}
}

// Without an order that waits, the bill is paid by the first cancel, and what is
// cancelled after that stays on it for its receipt.
func TestCancelledDishesStayOnABillThatIsPaid(t *testing.T) {
	w := newEmptyWaitingBill(t, true)
	var orders []database.Order
	for _, price := range []float64{10, 20, 30} {
		order := w.addWaiting(t, price)
		w.setStatus(t, order, database.OrderStatusApproved)
		orders = append(orders, order)
	}
	w.payAllBut(t, 100)
	w.setStatus(t, orders[0], database.OrderStatusOrderCancelled)
	w.is(t, database.BillStatusPaid, 5000, 900)
	w.setStatus(t, orders[1], database.OrderStatusOrderCancelled)
	require.EqualValues(t, 1, w.linesOf(t, orders[1]))
	w.is(t, database.BillStatusPaid, 5000, 2900)
}
