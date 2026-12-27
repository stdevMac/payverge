//go:build integration_postgres

package services

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Two staff screens send the same order out while a third cancels it. At most one
// delivery is made, none for a cancelled order is left, and the fee is charged once.
func TestOneOrderGetsOneDelivery_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	service := NewDeliveryService(db, nil)
	for round := range 40 {
		bill := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: v.table(t).ID}
		require.NoError(t, database.CreateBill(bill, []database.BillItem{}))
		order := &database.Order{BillID: bill.ID, BusinessID: v.business.ID, Status: database.OrderStatusPending, CreatedBy: "staff:1"}
		require.NoError(t, database.CreateExtraOrderTx(db, order, []database.OrderItem{{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: 10, Subtotal: 10}}))
		var made atomic.Int64
		create := func() error {
			_, err := service.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: v.business.ID, BillID: bill.ID, OrderID: &order.ID, CustomerName: "G", CustomerPhone: "1", DeliveryFee: 5})
			if err == nil {
				made.Add(1)
			}
			if errors.Is(err, ErrOrderHasDelivery) || errors.Is(err, ErrOrderCancelled) {
				return nil
			}
			return err
		}
		cancel := func() error {
			err := database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, "owner", "")
			if errors.Is(err, database.ErrDeliveryLinkedCancel) {
				return nil // it has a delivery, which has to be cancelled instead
			}
			return err
		}
		steps := []func() error{create, create}
		if round%2 == 1 {
			steps = append(steps, cancel)
		}
		for i, err := range atOnce(steps...) {
			require.NoError(t, err, "round %d step %d", round, i)
		}
		require.NoError(t, db.First(order, order.ID).Error)
		want := int64(1)
		if order.Status == database.OrderStatusOrderCancelled {
			want = 0
		}
		require.Equal(t, want, made.Load(), "round %d", round)
		require.Equal(t, want*500, loadTestBill(t, db, bill.ID).TotalAmount, "round %d", round)
	}
}

// The refund of a delivery fee ends its alert on the production schema too.
func TestRefundingTheDeliveryFeeEndsTheAlert_Postgres(t *testing.T) {
	v := newLockVenue(t)
	w := &waitingOrderBill{svc: NewDeliveryService(database.GetDB(), nil), bill: database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: v.table(t).ID}}
	require.NoError(t, database.CreateBill(&w.bill, []database.BillItem{}))
	d := w.deliver(t, w.addWaiting(t, 29), 10)
	require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
		Updates(map[string]any{"subtotal": 2000, "total_amount": 3000}).Error)
	w.paid(t, 3000)
	require.NoError(t, w.svc.CancelDeliveryOrder(d.ID, "closed", "owner"))
	w.is(t, database.BillStatusPaid, 3000, 1000)
	w.refund(t, 1000)
	w.is(t, database.BillStatusPaid, 2000, 0)
}
