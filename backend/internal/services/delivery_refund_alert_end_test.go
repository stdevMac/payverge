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

// The bill charged only the fee of a delivery whose order still waited. Once all
// of it went back, nothing is left to refund.
func TestRefundingThePaidFeeEndsTheAlert(t *testing.T) {
	for _, atTable := range []bool{false, true} {
		for _, byGuest := range []bool{false, true} {
			for _, parts := range [][]int64{{1000}, {400, 600}} {
				t.Run(map[bool]string{false: "own bill", true: "table"}[atTable]+map[bool]string{false: ", staff", true: ", guest"}[byGuest], func(t *testing.T) {
					w := newWaitingOrderBill(t, atTable, 0, 58)
					require.NoError(t, w.svc.db.AutoMigrate(&database.BusinessRevenueAggregate{}, &database.CompVoidAudit{}))
					w.setStatus(t, w.waiting, database.OrderStatusOrderCancelled)
					require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
						Updates(map[string]any{"paid_amount": 1000, "status": database.BillStatusPaid}).Error)
					if byGuest {
						var order database.Order
						require.NoError(t, w.svc.db.First(&order, *w.delivery.OrderID).Error)
						done, err := database.CancelPendingGuestOrder(&order, "", time.Now())
						require.NoError(t, err)
						require.True(t, done)
					} else {
						require.NoError(t, w.svc.CancelDeliveryOrder(w.delivery.ID, "closed", "owner"))
					}
					for i, amount := range parts {
						if atTable || !byGuest {
							require.Len(t, w.alerts(t), 1, "before refund %d", i)
						}
						payment := database.Payment{BillID: w.bill.ID, Amount: amount, TxHash: t.Name() + string(rune('a'+i)), Status: database.PaymentStatusConfirmed}
						require.NoError(t, w.svc.db.Create(&payment).Error)
						_, _, err := database.RefundBillPayment(w.bill.ID, payment.ID, "owner", "called off")
						require.NoError(t, err)
					}
					require.Empty(t, w.alerts(t))
				})
			}
		}
	}
}
