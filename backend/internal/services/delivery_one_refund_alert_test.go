package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// callOffs are the ways a delivery that staff made from a waiting order ends.
var callOffs = map[string]func(t *testing.T, w *waitingOrderBill, d *database.DeliveryOrder){
	"staff": func(t *testing.T, w *waitingOrderBill, d *database.DeliveryOrder) {
		require.NoError(t, w.svc.CancelDeliveryOrder(d.ID, "closed", "owner"))
	},
	"driver": func(t *testing.T, w *waitingOrderBill, d *database.DeliveryOrder) {
		require.NoError(t, w.svc.UpdateDeliveryStatus(d.ID, database.DeliveryStatusFailed, nil, "driver:1"))
	},
	"guest": func(t *testing.T, w *waitingOrderBill, d *database.DeliveryOrder) {
		var order database.Order
		require.NoError(t, w.svc.db.First(&order, *d.OrderID).Error)
		_, err := database.CancelPendingGuestOrder(&order, "", time.Now())
		require.NoError(t, err)
	},
}

func (w *waitingOrderBill) paid(t *testing.T, amount int64) {
	t.Helper()
	require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
		Updates(map[string]any{"paid_amount": amount, "status": database.BillStatusPaid, "settled_at": time.Now(), "closed_at": time.Now()}).Error)
}

func (w *waitingOrderBill) refund(t *testing.T, amount int64) {
	t.Helper()
	require.NoError(t, w.svc.db.AutoMigrate(&database.BusinessRevenueAggregate{}, &database.CompVoidAudit{}))
	payment := database.Payment{BillID: w.bill.ID, Amount: amount, TxHash: t.Name() + time.Now().String(), Status: database.PaymentStatusConfirmed}
	require.NoError(t, w.svc.db.Create(&payment).Error)
	_, _, err := database.RefundBillPayment(w.bill.ID, payment.ID, "owner", "called off")
	require.NoError(t, err)
}

func eachPlace(t *testing.T, run func(t *testing.T, atTable bool)) {
	for _, atTable := range []bool{false, true} {
		t.Run(map[bool]string{false: "own bill", true: "table"}[atTable], func(t *testing.T) { run(t, atTable) })
	}
}

// Up to 1.3.1 staff could send one order twice. Its deliveries are called off one
// by one, or together with the order, and staff see one alert for all of it.
func TestTwoDeliveriesOfOneOrderRaiseOneAlert(t *testing.T) {
	for name, callOff := range callOffs {
		for _, charged := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", dishes not on the bill", true: ", dishes on the bill"}[charged], func(t *testing.T) {
				eachPlace(t, func(t *testing.T, atTable bool) {
					w := newEmptyWaitingBill(t, atTable)
					order := w.addWaiting(t, 20)
					if charged {
						w.setStatus(t, order, database.OrderStatusApproved)
						require.NoError(t, w.svc.db.Model(&order).Update("status", database.OrderStatusPending).Error)
					}
					first := w.deliver(t, order, 10)
					second := *first
					second.ID, second.DeliveryNumber, second.DeliveryFee = 0, first.DeliveryNumber+"-2", 500
					require.NoError(t, w.svc.db.Create(&second).Error)
					bill := loadTestBill(t, w.svc.db, w.bill.ID)
					require.NoError(t, w.svc.db.Model(&bill).Update("total_amount", bill.TotalAmount+500).Error)
					total := bill.TotalAmount
					w.paid(t, total)

					callOff(t, w, first)
					require.Len(t, w.alerts(t), 1)
					callOff(t, w, &second)
					w.is(t, database.BillStatusPaid, total, total)
					w.refund(t, total)
					require.Empty(t, w.alerts(t))
				})
			})
		}
	}
}

// The bill was paid with a dish and the fee of a delivery. When the delivery is
// called off only its fee goes back, and that ends the alert.
func TestRefundingTheDeliveryFeeEndsTheAlert(t *testing.T) {
	for name, callOff := range callOffs {
		t.Run(name, func(t *testing.T) {
			eachPlace(t, func(t *testing.T, atTable bool) {
				w := newEmptyWaitingBill(t, atTable)
				eaten := w.addWaiting(t, 20)
				w.setStatus(t, eaten, database.OrderStatusApproved)
				d := w.deliver(t, w.addWaiting(t, 29), 10)
				w.paid(t, 3000)

				callOff(t, w, d)
				w.is(t, database.BillStatusPaid, 3000, 1000)
				require.Equal(t, database.OperationalAlertResourceTypeDelivery, w.alerts(t)[0].ResourceType)
				w.refund(t, 400)
				require.Len(t, w.alerts(t), 1)
				require.Contains(t, w.alerts(t)[0].Body, "Refund the guest 600¢")
				w.refund(t, 600)
				w.is(t, database.BillStatusPaid, 2000, 0)
			})
		})
	}
}

// What the guests should get back is not in the data when a delivery had no order
// of its own, or failed after its dishes went out. Staff close that alert.
func TestTheAlertStaysWhenOnlyStaffKnowWhatIsOwed(t *testing.T) {
	eachPlace(t, func(t *testing.T, atTable bool) {
		for _, withOrder := range []bool{false, true} {
			w := newEmptyWaitingBill(t, atTable)
			order := w.addWaiting(t, 20)
			w.setStatus(t, order, database.OrderStatusApproved)
			request := CreateDeliveryOrderRequest{BusinessID: w.bill.BusinessID, BillID: w.bill.ID, CustomerName: "G", CustomerPhone: "1", DeliveryFee: 10}
			if withOrder {
				request.OrderID = &order.ID
			}
			d, err := w.svc.CreateDeliveryOrder(request)
			require.NoError(t, err)
			require.NoError(t, w.svc.db.Model(&order).Update("status", database.OrderStatusOrderDelivered).Error)
			w.paid(t, 3000)
			require.NoError(t, w.svc.UpdateDeliveryStatus(d.ID, database.DeliveryStatusFailed, nil, "driver:1"))
			require.Len(t, w.alerts(t), 1)
			w.refund(t, 1000)
			require.Len(t, w.alerts(t), 1, "with an order: %v", withOrder)
			w.refund(t, 2000)
			require.Empty(t, w.alerts(t))
		}
	})
}
