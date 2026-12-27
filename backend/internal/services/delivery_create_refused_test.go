package services

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A delivery that staff make is charged on its bill and delivers its order, so
// both must still be live, and an order goes out once.
func TestCreateDeliveryOrderRefusesABillOrOrderThatIsOver(t *testing.T) {
	cases := map[string]struct {
		before func(t *testing.T, w *waitingOrderBill)
		want   error
	}{
		"cancelled order": {func(t *testing.T, w *waitingOrderBill) {
			w.setStatus(t, w.waiting, database.OrderStatusOrderCancelled)
		}, ErrOrderCancelled},
		"order with a live delivery": {func(t *testing.T, w *waitingOrderBill) {
			w.deliver(t, w.waiting, 3)
		}, ErrOrderHasDelivery},
		"order that is on its way": {func(t *testing.T, w *waitingOrderBill) {
			d := w.deliver(t, w.waiting, 3)
			require.NoError(t, w.svc.db.Model(d).Update("status", database.DeliveryStatusInTransit).Error)
		}, ErrOrderHasDelivery},
	}
	for _, status := range []database.BillStatus{database.BillStatusPaid, database.BillStatusClosed, database.BillStatusVoided, database.BillStatusAbandoned} {
		cases[string(status)+" bill"] = struct {
			before func(t *testing.T, w *waitingOrderBill)
			want   error
		}{func(t *testing.T, w *waitingOrderBill) {
			require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).Update("status", status).Error)
		}, database.ErrBillNotOpen}
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWaitingOrderBill(t, false, 0, 58)
			tc.before(t, w)
			before := loadTestBill(t, w.svc.db, w.bill.ID)
			var deliveries int64
			require.NoError(t, w.svc.db.Model(&database.DeliveryOrder{}).Count(&deliveries).Error)

			_, err := w.svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: w.bill.BusinessID, BillID: w.bill.ID,
				OrderID: &w.waiting.ID, CustomerName: "G", CustomerPhone: "1", DeliveryFee: 10})
			require.ErrorIs(t, err, tc.want)

			var after int64
			require.NoError(t, w.svc.db.Model(&database.DeliveryOrder{}).Count(&after).Error)
			require.Equal(t, deliveries, after)
			require.Equal(t, before.TotalAmount, loadTestBill(t, w.svc.db, w.bill.ID).TotalAmount)
		})
	}
}

// Staff may still send an order that waits, is accepted or was sent out before,
// from an open or partly paid bill, and a delivery for the check itself.
func TestCreateDeliveryOrderStillTakesLiveBillsAndOrders(t *testing.T) {
	for _, status := range []database.BillStatus{database.BillStatusOpen, database.BillStatusPartial} {
		for _, order := range []database.OrderStatus{database.OrderStatusPending, database.OrderStatusApproved, database.OrderStatusOrderReady} {
			w := newWaitingOrderBill(t, false, 0, 58)
			require.NoError(t, w.svc.db.Model(&w.waiting).Update("status", order).Error)
			require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).Update("status", status).Error)
			first := w.deliver(t, w.waiting, 3)
			require.NoError(t, w.svc.db.Model(first).Update("status", database.DeliveryStatusFailed).Error)
			w.deliver(t, w.waiting, 3)
			_, err := w.svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: w.bill.BusinessID, BillID: w.bill.ID, CustomerName: "G", CustomerPhone: "1"})
			require.NoError(t, err)
		}
	}
}

// BenchmarkCreateDeliveryOrderSQLite is a delivery with a fee that staff make
// from an order.
func BenchmarkCreateDeliveryOrderSQLite(b *testing.B) {
	t := &testing.T{}
	db := setupHospitalityServiceTestDB(t)
	svc := NewDeliveryService(db, nil)
	business := createTestHospitalityBusiness(t, db, "create-delivery-bench")
	bill := database.Bill{BusinessID: business.ID, Status: database.BillStatusOpen}
	if err := database.CreateBill(&bill, nil); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for range b.N {
		b.StopTimer()
		order := database.Order{BillID: bill.ID, BusinessID: business.ID, Status: database.OrderStatusPending, CreatedBy: "staff:1"}
		if err := database.CreateExtraOrderTx(db, &order, []database.OrderItem{{MenuItemID: "d", MenuItemName: "D", Quantity: 1, Price: 5, Subtotal: 5}}); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if _, err := svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: business.ID, BillID: bill.ID, OrderID: &order.ID,
			CustomerName: "G", CustomerPhone: "1", DeliveryFee: 1}); err != nil {
			b.Fatal(err)
		}
	}
}
