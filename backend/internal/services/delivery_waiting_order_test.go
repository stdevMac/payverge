package services

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// waitingOrderBill is a bill, at a table or not, with 2.00 paid. It charges only
// the fee (10.00) of a delivery that staff made from an order, and another order
// waits. Neither order's dishes are on the bill yet.
type waitingOrderBill struct {
	svc      *DeliveryService
	bill     database.Bill
	delivery *database.DeliveryOrder
	waiting  database.Order
}

func newWaitingOrderBill(t *testing.T, atTable bool, paid int64, waitingPrice float64) *waitingOrderBill {
	t.Helper()
	svc, businessID := newTableCheckTestService(t)
	w := &waitingOrderBill{svc: svc, bill: database.Bill{BusinessID: businessID, Status: database.BillStatusOpen}}
	if atTable {
		w.bill.TableID = createTestTable(t, svc.db, businessID, "W", 4).ID
	}
	require.NoError(t, database.CreateBill(&w.bill, nil))
	sent := w.addWaiting(t, 29)
	w.waiting = w.addWaiting(t, waitingPrice)
	w.delivery = w.deliver(t, sent, 10)
	if paid > 0 {
		require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
			Updates(map[string]any{"paid_amount": paid, "status": database.BillStatusPartial}).Error)
	}
	return w
}

func (w *waitingOrderBill) addWaiting(t *testing.T, price float64) database.Order {
	t.Helper()
	order := database.Order{BillID: w.bill.ID, BusinessID: w.bill.BusinessID, Status: database.OrderStatusPending, CreatedBy: "staff:1"}
	require.NoError(t, database.CreateExtraOrderTx(w.svc.db, &order, []database.OrderItem{
		{MenuItemID: "dish", MenuItemName: "Dish", Quantity: 1, Price: price, Subtotal: price}}))
	return order
}

func (w *waitingOrderBill) deliver(t *testing.T, order database.Order, fee float64) *database.DeliveryOrder {
	t.Helper()
	delivery, err := w.svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: w.bill.BusinessID, BillID: w.bill.ID, OrderID: &order.ID,
		CustomerName: "G", CustomerPhone: "1", DeliveryFee: fee})
	require.NoError(t, err)
	return delivery
}

// alerts are the refund alerts that staff still see.
func (w *waitingOrderBill) alerts(t *testing.T) []database.OperationalAlert {
	t.Helper()
	return slices.DeleteFunc(findRefundReviewAlerts(t, w.svc, w.bill.BusinessID), func(a database.OperationalAlert) bool {
		return a.Status == database.OperationalAlertStatusResolved
	})
}

// is checks the bill, and that one alert asks for what is too much on it, if
// anything is.
func (w *waitingOrderBill) is(t *testing.T, status database.BillStatus, total, due int64) {
	t.Helper()
	bill := loadTestBill(t, w.svc.db, w.bill.ID)
	require.Equal(t, status, bill.Status)
	require.Equal(t, total, bill.TotalAmount)
	require.Equal(t, status == database.BillStatusOpen || status == database.BillStatusPartial, bill.ClosedAt == nil)
	got, err := database.BillRefundDueCents(w.svc.db, &bill)
	require.NoError(t, err)
	require.Equal(t, due, got)
	alerts := w.alerts(t)
	if due == 0 {
		require.Empty(t, alerts)
		return
	}
	require.Len(t, alerts, 1)
	require.Contains(t, alerts[0].Body, "Refund the guest "+strconv.FormatInt(due, 10)+"¢")
}

func forEachWaitingOrderBill(t *testing.T, paid int64, price float64, run func(t *testing.T, w *waitingOrderBill)) {
	for _, atTable := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			name := map[bool]string{false: "own bill", true: "table"}[atTable] + map[bool]string{false: ", cancelled", true: ", failed"}[failed]
			t.Run(name, func(t *testing.T) {
				w := newWaitingOrderBill(t, atTable, paid, price)
				if failed {
					require.NoError(t, w.svc.UpdateDeliveryStatus(w.delivery.ID, database.DeliveryStatusFailed, nil, "driver:1"))
				} else {
					require.NoError(t, w.svc.CancelDeliveryOrder(w.delivery.ID, "closed", "owner"))
				}
				run(t, w)
			})
		}
	}
}

// A small part is paid and the called-off delivery was all the bill charged. The
// order that waits can still be accepted, and then the money pays for it.
func TestPartPaidBillStillTakesItsWaitingOrder(t *testing.T) {
	forEachWaitingOrderBill(t, 200, 58, func(t *testing.T, w *waitingOrderBill) {
		w.is(t, database.BillStatusPartial, 0, 200)
		require.NoError(t, database.SettleBillAfterCancel(w.bill.ID))
		w.is(t, database.BillStatusPartial, 0, 200)
		require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusApproved, "owner", ""))
		w.is(t, database.BillStatusPartial, 5800, 0)

		// It is cancelled after all: the money is asked back again, and nothing waits.
		require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusOrderCancelled, "owner", ""))
		w.is(t, database.BillStatusPaid, 0, 200)
	})
}

// The order costs less than what is paid: the bill is paid, and the alert asks
// for the rest only.
func TestWaitingOrderThatCostsLessThanWhatIsPaid(t *testing.T) {
	forEachWaitingOrderBill(t, 200, 1.5, func(t *testing.T, w *waitingOrderBill) {
		require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusApproved, "owner", ""))
		w.is(t, database.BillStatusPaid, 150, 50)
	})
}

// Accepting one order leaves the bill open for the next one.
func TestCoveredBillWaitsForEveryOrder(t *testing.T) {
	forEachWaitingOrderBill(t, 200, 1.5, func(t *testing.T, w *waitingOrderBill) {
		next := w.addWaiting(t, 0.5)
		require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusApproved, "owner", ""))
		w.is(t, database.BillStatusPartial, 150, 50)
		require.NoError(t, database.UpdateOrderStatus(next.ID, database.OrderStatusApproved, "owner", ""))
		w.is(t, database.BillStatusPaid, 200, 0)
	})
}

// Without the waiting order the bill ends as if it had never been there.
func TestRejectingTheWaitingOrderEndsTheBill(t *testing.T) {
	reject := map[string]func(t *testing.T, w *waitingOrderBill){
		"by staff": func(t *testing.T, w *waitingOrderBill) {
			require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusOrderCancelled, "owner", ""))
		},
		"by the guest": func(t *testing.T, w *waitingOrderBill) {
			done, err := database.CancelPendingGuestOrder(&w.waiting, "", time.Now())
			require.NoError(t, err)
			require.True(t, done)
		},
		"as a delivery": func(t *testing.T, w *waitingOrderBill) {
			second := w.deliver(t, w.waiting, 1.5)
			require.NoError(t, w.svc.RejectDeliveryByOrder(w.bill.BusinessID, w.waiting.ID, "owner", "closed"))
			require.NoError(t, w.svc.db.First(second, second.ID).Error)
			require.Equal(t, database.DeliveryStatusCancelled, second.Status)
		},
	}
	for name, run := range reject {
		t.Run(name, func(t *testing.T) {
			forEachWaitingOrderBill(t, 200, 58, func(t *testing.T, w *waitingOrderBill) {
				run(t, w)
				w.is(t, database.BillStatusPaid, 0, 200)
			})
			t.Run("nothing paid", func(t *testing.T) {
				forEachWaitingOrderBill(t, 0, 58, func(t *testing.T, w *waitingOrderBill) {
					w.is(t, database.BillStatusOpen, 0, 0)
					run(t, w)
					if w.bill.TableID != 0 {
						w.is(t, database.BillStatusOpen, 0, 0) // its guests still sit there
						return
					}
					if name == "as a delivery" { // its fee was never paid
						w.is(t, database.BillStatusAbandoned, 150, 0)
						return
					}
					w.is(t, database.BillStatusVoided, 0, 0)
				})
			})
		})
	}
}

// Staff give the money back before they decide about the order.
func TestRefundWhileAnOrderWaits(t *testing.T) {
	for _, accept := range []bool{true, false} {
		forEachWaitingOrderBill(t, 200, 58, func(t *testing.T, w *waitingOrderBill) {
			require.NoError(t, w.svc.db.AutoMigrate(&database.BusinessRevenueAggregate{}, &database.CompVoidAudit{}))
			for i, amount := range []int64{50, 150} {
				payment := database.Payment{BillID: w.bill.ID, Amount: amount, TxHash: uuid.NewString(), Status: database.PaymentStatusConfirmed}
				require.NoError(t, w.svc.db.Create(&payment).Error)
				_, _, err := database.RefundBillPayment(w.bill.ID, payment.ID, "owner", "called off")
				require.NoError(t, err)
				if i == 0 {
					w.is(t, database.BillStatusPartial, 0, 150)
				}
			}
			w.is(t, database.BillStatusOpen, 0, 0)
			if accept {
				require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusApproved, "owner", ""))
				w.is(t, database.BillStatusOpen, 5800, 0)
				return
			}
			require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusOrderCancelled, "owner", ""))
			if w.bill.TableID != 0 {
				w.is(t, database.BillStatusOpen, 0, 0)
				return
			}
			w.is(t, database.BillStatusVoided, 0, 0)
		})
	}
}

// An alert that staff closed stays closed when the order is accepted.
func TestClosedRefundAlertDoesNotComeBack(t *testing.T) {
	forEachWaitingOrderBill(t, 200, 1.5, func(t *testing.T, w *waitingOrderBill) {
		require.NoError(t, w.svc.db.Model(&database.OperationalAlert{}).Where("id = ?", w.alerts(t)[0].ID).
			Update("status", database.OperationalAlertStatusResolved).Error)
		require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusApproved, "owner", ""))
		require.Empty(t, w.alerts(t))
	})
}

// Whatever else makes the bill dearer uses up the money too.
func TestAlertFollowsABillThatGrows(t *testing.T) {
	grow := map[string]func(t *testing.T, w *waitingOrderBill, price float64){
		"a dish added by staff": func(t *testing.T, w *waitingOrderBill, price float64) {
			business := database.Business{ID: w.bill.BusinessID}
			require.NoError(t, w.svc.db.First(&business).Error)
			bill, items, err := database.GetBillByID(w.bill.ID)
			require.NoError(t, err)
			items = append(items, database.BillItem{ID: uuid.NewString(), MenuItemID: "x", Name: "X", Quantity: 1, Price: price, Subtotal: price})
			require.NoError(t, database.ApplyBillTotals(w.svc.db, bill, items, &business))
			require.NoError(t, database.UpdateBill(bill, items))
		},
		"a new delivery fee": func(t *testing.T, w *waitingOrderBill, price float64) { w.deliver(t, w.waiting, price) },
	}
	for name, run := range grow {
		t.Run(name, func(t *testing.T) {
			forEachWaitingOrderBill(t, 200, 58, func(t *testing.T, w *waitingOrderBill) {
				run(t, w, 1.5)
				w.is(t, database.BillStatusPartial, 150, 50)
			})
			forEachWaitingOrderBill(t, 200, 58, func(t *testing.T, w *waitingOrderBill) {
				run(t, w, 3)
				w.is(t, database.BillStatusPartial, 300, 0)
			})
		})
	}
}

// So does what a guest orders next. The bill stays open for the order of staff.
func TestAlertFollowsTheNextGuestOrder(t *testing.T) {
	checkout, table := setupGuestCheckoutTest(t)
	require.NoError(t, checkout.db.AutoMigrate(&database.DeliveryOrder{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}, &database.PrintJob{}, &database.InventoryMovement{}))
	w := &waitingOrderBill{svc: &DeliveryService{db: checkout.db}}
	first, err := checkout.Checkout(t.Context(), checkoutInput(table.TableCode, uuid.NewString()))
	require.NoError(t, err)
	w.bill = first.Bill
	price := first.Bill.TotalAmount
	w.addWaiting(t, 58)
	require.NoError(t, checkout.db.Model(&w.bill).Updates(map[string]any{"paid_amount": price - 1, "status": database.BillStatusPartial}).Error)
	require.NoError(t, database.UpdateOrderStatus(first.Order.ID, database.OrderStatusOrderCancelled, "owner", ""))
	w.is(t, database.BillStatusPartial, 0, price-1)
	require.NoError(t, checkout.db.Model(&w.bill).Updates(map[string]any{"paid_amount": price + 1}).Error)
	require.NoError(t, database.SettleBillAfterCancel(w.bill.ID))
	_, err = checkout.Checkout(t.Context(), checkoutInput(table.TableCode, uuid.NewString()))
	require.NoError(t, err)
	w.is(t, database.BillStatusPartial, price, 1)
}

// A delivery without an order raises an alert of its own. It ends when the
// waiting order uses up the money.
func TestAlertOfADeliveryWithoutOrderEndsWithTheMoney(t *testing.T) {
	for _, atTable := range []bool{false, true} {
		for price, want := range map[float64]int{58: 0, 1.5: 1} {
			w := newWaitingOrderBill(t, atTable, 200, price)
			sent := *w.delivery.OrderID
			require.NoError(t, w.svc.db.Model(w.delivery).Update("order_id", nil).Error)
			require.NoError(t, w.svc.db.Delete(&database.Order{}, sent).Error)
			require.NoError(t, w.svc.CancelDeliveryOrder(w.delivery.ID, "closed", "owner"))
			require.Equal(t, database.BillStatusPartial, loadTestBill(t, w.svc.db, w.bill.ID).Status)
			require.Len(t, w.alerts(t), 1)
			require.NoError(t, database.UpdateOrderStatus(w.waiting.ID, database.OrderStatusApproved, "owner", ""))
			require.Len(t, w.alerts(t), want, "table %v", atTable)
		}
	}
}
