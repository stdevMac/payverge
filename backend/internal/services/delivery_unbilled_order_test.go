package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// unbilledDelivery is a delivery (fee 10.00) that staff made through the API from
// a waiting order of 2 dishes at 29.00. Its request said that the bill does not
// charge them yet, unless onBill.
func unbilledDelivery(t *testing.T, onBill bool) (*DeliveryService, *database.Bill, *database.Order, *database.DeliveryOrder) {
	t.Helper()
	svc, businessID := newDeliveryTestService(t)
	migrateOperationalAlerts(t, svc)
	dish := database.OrderItem{MenuItemID: "dish", MenuItemName: "Dish", Quantity: 2, Price: 29, Subtotal: 58}
	bill := &database.Bill{BusinessID: businessID, Status: database.BillStatusOpen}
	var lines []database.BillItem
	if onBill {
		lines = []database.BillItem{{ID: uuid.NewString(), MenuItemID: "dish", Name: "Dish", Quantity: 2, Price: 29, Subtotal: 58}}
		bill.Subtotal, bill.TotalAmount = 5800, 5800
	}
	require.NoError(t, database.CreateBill(bill, lines))
	order := &database.Order{BillID: bill.ID, BusinessID: businessID, Status: database.OrderStatusPending, CreatedBy: "staff:1"}
	create := database.CreateExtraOrderTx
	if onBill {
		create = database.CreateOrderForBilledLinesTx
	}
	require.NoError(t, create(svc.db, order, []database.OrderItem{dish}))
	delivery, err := svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: businessID, BillID: bill.ID, OrderID: &order.ID,
		CustomerName: "G", CustomerPhone: "1", DeliveryFee: 10})
	require.NoError(t, err)
	return svc, bill, order, delivery
}

// Accepting a delivery charges its dishes once, also when the guest pays before
// the kitchen starts.
func TestAcceptingADeliveryChargesAnOrderThatIsNotOnTheBill(t *testing.T) {
	for _, onBill := range []bool{false, true} {
		for _, mode := range []database.DeliveryPaymentMode{database.DeliveryPaymentCashOnDelivery, database.DeliveryPaymentOnline} {
			t.Run(string(mode), func(t *testing.T) {
				svc, bill, order, delivery := unbilledDelivery(t, onBill)
				var business database.Business
				require.NoError(t, svc.db.First(&business, bill.BusinessID).Error)
				want := database.Bill{BusinessID: bill.BusinessID}
				require.NoError(t, database.ApplyBillTotals(svc.db, &want, []database.BillItem{{Price: 29, Quantity: 2, Subtotal: 58}}, &business))
				if onBill {
					want.TotalAmount = 5800 // as the bill was stored
				}
				charged := func(when string) {
					t.Helper()
					got := loadTestBill(t, svc.db, bill.ID)
					require.EqualValues(t, 5800, got.Subtotal, when)
					require.Equal(t, want.TotalAmount+1000, got.TotalAmount, when)
					var lines []database.BillItem
					require.NoError(t, svc.db.Where("bill_id = ?", bill.ID).Find(&lines).Error)
					require.Len(t, lines, 1, when)
					require.Equal(t, order.ID, *lines[0].OrderID, when)
				}

				result, err := svc.AcceptDeliveryByOrder(bill.BusinessID, order.ID, "staff:1", mode)
				require.NoError(t, err)
				charged("accepted")
				if mode == database.DeliveryPaymentOnline {
					require.True(t, result.AwaitingPayment, "the guest is asked for the dishes too")
					require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
						Updates(map[string]any{"status": database.BillStatusPaid, "paid_amount": want.TotalAmount + 1000}).Error)
					require.NoError(t, svc.HandleDeliveryBillPaid(bill.ID))
					charged("paid")
				}
				require.NoError(t, svc.db.First(order, order.ID).Error)
				require.Equal(t, database.OrderStatusApproved, order.Status)
				_, err = svc.AcceptDeliveryByOrder(bill.BusinessID, order.ID, "staff:1", mode)
				require.ErrorIs(t, err, ErrDeliveryInvalidState)
				charged("accepted twice")

				// The dishes are the delivery's: they go when it is called off,
				// and nothing is left.
				if mode == database.DeliveryPaymentCashOnDelivery {
					require.NoError(t, svc.CancelDeliveryOrder(delivery.ID, "closed", "owner"))
					require.Equal(t, database.BillStatusVoided, loadTestBill(t, svc.db, bill.ID).Status)
				}
			})
		}
	}
}

// A settled bill takes no more dishes, so the delivery cannot be accepted and
// nothing starts.
func TestAcceptingADeliveryWhoseDishesNoBillTakes(t *testing.T) {
	svc, bill, order, delivery := unbilledDelivery(t, false)
	require.NoError(t, svc.db.Model(bill).Updates(map[string]any{"status": database.BillStatusPaid, "paid_amount": 1000}).Error)
	_, err := svc.AcceptDeliveryByOrder(bill.BusinessID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.ErrorContains(t, err, "bill is not open")
	require.NoError(t, svc.db.First(delivery, delivery.ID).Error)
	require.Equal(t, database.DeliveryStatusPending, delivery.Status)
	require.NoError(t, svc.db.First(order, order.ID).Error)
	require.Equal(t, database.OrderStatusPending, order.Status)
}

// A refused accept charges nothing: another venue's order, or one that is no
// delivery.
func TestARefusedAcceptChargesNothing(t *testing.T) {
	svc, bill, order, delivery := unbilledDelivery(t, false)
	_, err := svc.AcceptDeliveryByOrder(bill.BusinessID+1, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.ErrorIs(t, err, ErrDeliveryOrderNotFound)
	require.NoError(t, svc.db.Delete(delivery).Error)
	_, err = svc.AcceptDeliveryByOrder(bill.BusinessID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.ErrorIs(t, err, ErrDeliveryOrderNotFound)
	require.Zero(t, loadTestBill(t, svc.db, bill.ID).Subtotal)
}
