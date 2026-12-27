package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The guest paid the fee of a delivery and cancels its order while it waits.
// Staff hear of the refund once, as when they cancel it themselves.
func TestGuestCancelAsksForThePaidDeliveryFee(t *testing.T) {
	cancel := map[string]func(t *testing.T, w *waitingOrderBill){
		"guest": func(t *testing.T, w *waitingOrderBill) {
			var order database.Order
			require.NoError(t, w.svc.db.First(&order, *w.delivery.OrderID).Error)
			for _, want := range []bool{true, false} {
				done, err := database.CancelPendingGuestOrder(&order, "", time.Now())
				require.NoError(t, err)
				require.Equal(t, want, done)
			}
		},
		"staff": func(t *testing.T, w *waitingOrderBill) {
			require.NoError(t, w.svc.CancelDeliveryOrder(w.delivery.ID, "closed", "owner"))
		},
	}
	for name, run := range cancel {
		for _, atTable := range []bool{true, false} {
			for _, tip := range []bool{false, true} { // the driver's tip instead of a fee
				for _, paid := range []int64{0, 1000} {
					t.Run(name, func(t *testing.T) {
						w := newWaitingOrderBill(t, atTable, 0, 58)
						if tip {
							require.NoError(t, w.svc.db.Model(w.delivery).Updates(map[string]any{"delivery_fee": 0, "driver_tip": 1000}).Error)
						}
						if paid > 0 {
							require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
								Updates(map[string]any{"paid_amount": paid, "status": database.BillStatusPaid}).Error)
						}
						run(t, w)
						alerts := w.alerts(t)
						if paid == 0 {
							require.Empty(t, alerts)
							return
						}
						require.Len(t, alerts, 1)
						alert := alerts[0]
						require.Equal(t, database.OperationalAlertResourceTypeDelivery, alert.ResourceType)
						require.EqualValues(t, w.delivery.ID, alert.ResourceID)
						require.Equal(t, "Paid delivery cancelled — refund review needed", alert.Title)
						require.Contains(t, alert.Body, "is cancelled but the guest has paid")
						require.Contains(t, string(alert.Metadata), `"reason":"cancelled"`)
					})
				}
			}
		}
	}
}
