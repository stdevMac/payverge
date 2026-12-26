//go:build integration_postgres

package services

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// guestTable is a free table where a guest has just ordered one burger, so the
// checkout opened the bill by itself.
func (v *moneyRaceVenue) guestTable(t *testing.T) (*database.Table, database.Bill, database.Order) {
	t.Helper()
	table := &database.Table{BusinessID: v.business.ID, TableCode: fmt.Sprintf("CANCEL%d", v.next()), Name: "guest", Capacity: 4, IsActive: true}
	require.NoError(t, v.db.Create(table).Error)
	result, err := NewGuestCheckoutService(v.db).Checkout(context.Background(), checkoutInput(table.TableCode, "first"+table.TableCode))
	require.NoError(t, err)
	return table, v.bill(t, result.Bill.ID), result.Order
}

func (v *moneyRaceVenue) cancel(orderID uint, limits ...database.BillReductionLimit) func() error {
	return func() error {
		return database.UpdateOrderStatus(orderID, database.OrderStatusOrderCancelled, "staff:1", "sold out", limits...)
	}
}

func (v *moneyRaceVenue) orderStatus(t *testing.T, id uint) database.OrderStatus {
	t.Helper()
	var order database.Order
	require.NoError(t, v.db.First(&order, id).Error)
	return order.Status
}

// Cancelling the only order of a guest's bill voids the bill. A payment for the
// same bill must land on a bill that is still there, or not at all.
func TestCancelOfTheOnlyOrderRacesAPayment(t *testing.T) {
	v := newMoneyRaceVenue(t)

	t.Run("cancel first", func(t *testing.T) {
		_, bill, order := v.guestTable(t)
		cancelErr, payErr := v.lineUp(t, "bills", bill.ID, v.cancel(order.ID), v.cash(bill.ID, bill.TotalAmount))
		require.NoError(t, cancelErr)
		require.Error(t, payErr, "a voided bill takes no money")
		got := v.bill(t, bill.ID)
		require.Equal(t, database.BillStatusVoided, got.Status)
		require.Zero(t, got.PaidAmount)
		var payments int64
		require.NoError(t, v.db.Model(&database.AlternativePayment{}).Where("bill_id = ?", bill.ID).Count(&payments).Error)
		require.Zero(t, payments)
	})
	t.Run("payment first", func(t *testing.T) {
		_, bill, order := v.guestTable(t)
		payErr, cancelErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, bill.TotalAmount), v.cancel(order.ID))
		require.NoError(t, payErr)
		require.NoError(t, cancelErr)
		got := v.bill(t, bill.ID)
		require.NotEqual(t, database.BillStatusVoided, got.Status, "the money keeps its bill")
		require.EqualValues(t, 999, got.PaidAmount)
	})
	t.Run("payment first, limited staff", func(t *testing.T) {
		for _, limit := range []database.BillReductionLimit{database.ReductionBeforeKitchen, database.ReductionByKitchen} {
			_, bill, order := v.guestTable(t)
			payErr, cancelErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, bill.TotalAmount), v.cancel(order.ID, limit))
			require.NoError(t, payErr)
			require.ErrorIs(t, cancelErr, database.ErrReductionNeedsManager)
			require.Equal(t, database.OrderStatusPending, v.orderStatus(t, order.ID))
			require.EqualValues(t, 999, v.bill(t, bill.ID).TotalAmount)
		}
	})
}

// A guest orders again while the first order is being cancelled. The new order
// must be on a live bill whichever comes first.
func TestCancelOfTheOnlyOrderRacesANewOrder(t *testing.T) {
	v := newMoneyRaceVenue(t)
	liveBill := func(t *testing.T, table *database.Table) database.Bill {
		t.Helper()
		var live []database.Bill
		require.NoError(t, v.db.Where("table_id = ? AND status = ?", table.ID, database.BillStatusOpen).Find(&live).Error)
		require.Len(t, live, 1)
		var pending int64
		require.NoError(t, v.db.Model(&database.Order{}).Where("bill_id = ? AND status = ?", live[0].ID, database.OrderStatusPending).Count(&pending).Error)
		require.EqualValues(t, 1, pending)
		require.EqualValues(t, 999, live[0].TotalAmount)
		return live[0]
	}

	t.Run("cancel first", func(t *testing.T) {
		table, bill, order := v.guestTable(t)
		cancelErr, orderErr := v.lineUp(t, "bills", bill.ID, v.cancel(order.ID), v.checkout(table, nil))
		require.NoError(t, cancelErr)
		require.NoError(t, orderErr)
		require.Equal(t, database.BillStatusVoided, v.bill(t, bill.ID).Status)
		require.NotEqual(t, bill.ID, liveBill(t, table).ID, "the new order opens a new bill")
	})
	t.Run("cancel first, phone knows the bill", func(t *testing.T) {
		table, bill, order := v.guestTable(t)
		cancelErr, orderErr := v.lineUp(t, "bills", bill.ID, v.cancel(order.ID), v.checkout(table, &bill.ID))
		require.NoError(t, cancelErr)
		require.Error(t, orderErr, "no order may land on the voided bill")
		var orders int64
		require.NoError(t, v.db.Model(&database.Order{}).Where("bill_id = ?", bill.ID).Count(&orders).Error)
		require.EqualValues(t, 1, orders)
	})
	t.Run("new order first", func(t *testing.T) {
		table, bill, order := v.guestTable(t)
		orderErr, cancelErr := v.lineUp(t, "bills", bill.ID, v.checkout(table, nil), v.cancel(order.ID))
		require.NoError(t, orderErr)
		require.NoError(t, cancelErr)
		require.Equal(t, bill.ID, liveBill(t, table).ID, "the bill stays for the new order")
	})
}

// Staff cancel the only order of a counter, which frees it, while somebody pays
// the same bill: the bill is voided without money, or it keeps the money.
func TestStaffCancelAtACounterRacesAPayment(t *testing.T) {
	v := newMoneyRaceVenue(t)
	counterOrder := func(t *testing.T) (database.Bill, database.Order) {
		t.Helper()
		_, bill, order := v.guestTable(t)
		n := v.next()
		counter := &database.Counter{BusinessID: v.business.ID, CounterNumber: n, Name: fmt.Sprintf("Bar %d", n), IsActive: true}
		require.NoError(t, v.db.Create(counter).Error)
		require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]any{"table_id": 0, "counter_id": counter.ID}).Error)
		require.NoError(t, v.db.Model(&database.Order{}).Where("id = ?", order.ID).Update("created_by", "staff:1").Error)
		return bill, order
	}
	t.Run("cancel first", func(t *testing.T) {
		bill, order := counterOrder(t)
		cancelErr, payErr := v.lineUp(t, "bills", bill.ID, v.cancel(order.ID), v.cash(bill.ID, bill.TotalAmount))
		require.NoError(t, cancelErr)
		require.Error(t, payErr, "a voided bill takes no money")
		require.Equal(t, database.BillStatusVoided, v.bill(t, bill.ID).Status)
		require.Zero(t, v.bill(t, bill.ID).PaidAmount)
	})
	t.Run("payment first", func(t *testing.T) {
		bill, order := counterOrder(t)
		payErr, cancelErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, bill.TotalAmount), v.cancel(order.ID))
		require.NoError(t, payErr)
		require.NoError(t, cancelErr)
		require.NotEqual(t, database.BillStatusVoided, v.bill(t, bill.ID).Status, "the money keeps its bill")
		require.EqualValues(t, 999, v.bill(t, bill.ID).PaidAmount)
	})
}

// The decision is taken under the bill's lock: an approval that lands first
// ends what a waiter may take off.
func TestLimitedReductionRacesAnApproval(t *testing.T) {
	v := newMoneyRaceVenue(t)
	_, bill, order := v.guestTable(t)
	var line database.BillItem
	require.NoError(t, v.db.Where("order_id = ?", order.ID).First(&line).Error)
	approveErr, voidErr := v.lineUp(t, "bills", bill.ID, v.approve(order.ID), func() error {
		_, _, _, err := database.AdjustBillItemWithOrderChange(bill.ID, line.ID, "staff:1", nil, true, "mistake", database.ReductionBeforeKitchen)
		return err
	})
	require.NoError(t, approveErr)
	require.ErrorIs(t, voidErr, database.ErrReductionNeedsManager)
	require.EqualValues(t, 999, v.bill(t, bill.ID).TotalAmount)
}

// Accepting a delivery and editing its bill lock the same bill and order, so
// they must take them in the same sequence. The order ends with what the bill
// charges, also when it is from before the lines carried their order.
func TestAcceptingADeliveryRacesAnEditOfItsBill(t *testing.T) {
	v := newMoneyRaceVenue(t)
	require.NoError(t, v.db.Model(&v.business).Update("business_page_enabled", true).Error)
	createDeliverySettings(t, v.db, v.business.ID, nil)
	createDeliveryZone(t, v.db, v.business.ID, "Everywhere", func(zone *database.DeliveryZone) {
		zone.Boundaries = `{"postal_codes":["99999"]}`
		zone.MinimumOrderAmount = 0
	})
	for _, linked := range []bool{true, false} {
		for _, editFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("linked %v, edit first %v", linked, editFirst), func(t *testing.T) {
				request := tipCheckoutRequest(0)
				request.Items[0].Quantity = 3
				checkout, err := NewDeliveryService(v.db, nil).GuestDeliveryCheckout(v.business.ID, request)
				require.NoError(t, err)
				billID, orderID := checkout.Bill.ID, checkout.Order.ID
				lineID := deliveryLine(t, billID, "burger").ID
				if !linked {
					unlinkDeliveryLines(t, v.db, billID)
				}
				one := 1
				edit := func() error {
					_, _, err := database.AdjustBillItem(billID, lineID, "staff:1", &one, false, "")
					return err
				}
				accept := func() error { return database.ApproveDeliveryLinkedOrder(orderID, "staff:1") }
				first, second := accept, edit
				if editFirst {
					first, second = edit, accept
				}
				firstErr, secondErr := v.lineUp(t, "bills", billID, first, second)
				require.NoError(t, firstErr)
				require.NoError(t, secondErr)
				require.Equal(t, database.OrderStatusApproved, v.orderStatus(t, orderID))
				require.Equal(t, map[string]int{"burger": 1}, orderQuantities(t, orderID))
				line := deliveryLine(t, billID, "burger")
				require.Equal(t, 1, line.Quantity)
				require.NotNil(t, line.OrderID)
			})
		}
	}
}
