package database

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// captureTicketChanges registers a publisher for the test. It also records
// whether the bill event row was readable from outside any transaction when
// the hook ran: with one SQLite connection, a hook fired inside the
// transaction would block instead of finding it.
func captureTicketChanges(t *testing.T) *[]OrderTicketChange {
	t.Helper()
	var got []OrderTicketChange
	previous := orderTicketChangePublisher
	SetOrderTicketChangePublisher(func(change OrderTicketChange) {
		var event BillHistoryEvent
		assert.NoError(t, db.First(&event, change.BillEventID).Error, "the event must be committed before the hook runs")
		got = append(got, change)
	})
	t.Cleanup(func() { SetOrderTicketChangePublisher(previous) })
	return &got
}

func seedTicketChangeOrder(t *testing.T, lines ...string) (*Business, *Bill, *Order) {
	t.Helper()
	setupOrderTestDB(t)
	business := helperBusiness(t, 0, 0)
	bill := helperBill(t, business, nil, 0)
	items := make([]OrderItem, 0, len(lines))
	for _, id := range lines {
		items = append(items, OrderItem{
			ID: id, MenuItemID: "menu-" + id[:1], MenuItemName: "Dish " + id[:1], Quantity: 2, Price: 10, Subtotal: 20,
			Options: []MenuItemOption{{Name: "No salt"}}, SpecialRequests: "well done",
		})
	}
	order := helperOrder(t, business, bill, items)
	require.NoError(t, db.Model(order).Update("status", OrderStatusApproved).Error)
	billLines := make([]BillItem, 0, len(items))
	for _, item := range items {
		billLines = append(billLines, BillItem{
			ID: item.ID, MenuItemID: item.MenuItemID, Name: item.MenuItemName, Price: 10,
			Quantity: 2, Subtotal: 20, ItemType: "menu_item", OrderID: &order.ID,
		})
	}
	attachOrderBillLines(t, bill, order, billLines)
	return business, bill, order
}

func onlyBillEvent(t *testing.T, billID uint, eventType string) BillHistoryEvent {
	t.Helper()
	var events []BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", billID, eventType).Find(&events).Error)
	require.Len(t, events, 1)
	return events[0]
}

func TestOrderTicketChange_CancelFiresOnceWithEventID(t *testing.T) {
	business, bill, order := seedTicketChangeOrder(t, voidLineIDA, voidLineIDB)
	got := captureTicketChanges(t)

	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff@example.com", "guest left"))

	event := onlyBillEvent(t, bill.ID, BillHistoryEventOrderCanceled)
	want := []OrderTicketChange{{
		BusinessID: business.ID, OrderID: order.ID, BillEventID: event.ID,
		OrderCancelled: true, Actor: "staff@example.com",
	}}
	assert.Equal(t, want, *got)

	// Same status again is a no-op and must not announce the change twice.
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff@example.com", "guest left"))
	assert.Equal(t, want, *got)
}

func TestOrderTicketChange_OtherStatusesDoNotFire(t *testing.T) {
	_, _, order := seedTicketChangeOrder(t, voidLineIDA)
	got := captureTicketChanges(t)
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusInKitchen, "staff@example.com", ""))
	assert.Empty(t, *got)
}

func TestOrderTicketChange_VoidLineCarriesRemovedItem(t *testing.T) {
	business, bill, order := seedTicketChangeOrder(t, voidLineIDA, voidLineIDB)
	got := captureTicketChanges(t)

	_, _, err := AdjustBillItem(bill.ID, voidLineIDA, "manager@example.com", nil, true, "wrong dish")
	require.NoError(t, err)

	event := onlyBillEvent(t, bill.ID, BillHistoryEventItemVoided)
	assert.Equal(t, []OrderTicketChange{{
		BusinessID: business.ID, OrderID: order.ID, BillEventID: event.ID,
		OrderCancelled: false, Actor: "manager@example.com",
	}}, *got)

	raw, err := json.Marshal(event.Details["order_items"])
	require.NoError(t, err)
	var lines []OrderItem
	require.NoError(t, json.Unmarshal(raw, &lines))
	require.Len(t, lines, 1)
	removed := lines[0]
	assert.Equal(t, voidLineIDA, removed.ID)
	assert.Equal(t, 2, removed.Quantity)
	assert.Equal(t, "well done", removed.SpecialRequests)
	require.Len(t, removed.Options, 1)
	assert.Equal(t, "No salt", removed.Options[0].Name)

	// The line is gone, so a repeat fails and stays silent.
	_, _, err = AdjustBillItem(bill.ID, voidLineIDA, "manager@example.com", nil, true, "wrong dish")
	require.Error(t, err)
	assert.Len(t, *got, 1)
}

func TestOrderTicketChange_VoidLastLineIsACancel(t *testing.T) {
	_, bill, _ := seedTicketChangeOrder(t, voidLineOnly)
	got := captureTicketChanges(t)
	_, _, err := AdjustBillItem(bill.ID, voidLineOnly, "manager@example.com", nil, true, "wrong dish")
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.True(t, (*got)[0].OrderCancelled)
}

func TestOrderTicketChange_VoidLineOutsideAnyOrderDoesNotFire(t *testing.T) {
	_, bill, _ := seedTicketChangeOrder(t, voidLineIDA)
	got := captureTicketChanges(t)
	// A line staff added straight to the check never reached the kitchen.
	raw, err := json.Marshal([]BillItem{{ID: voidLineIDB, Name: "Corkage", Price: 5, Quantity: 1, Subtotal: 5, ItemType: "menu_item"}})
	require.NoError(t, err)
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("items", string(raw)).Error)

	_, _, err = AdjustBillItem(bill.ID, voidLineIDB, "manager@example.com", nil, true, "not charged")
	require.NoError(t, err)
	assert.Empty(t, *got)
}

func TestOrderTicketChange_LowerQuantityCarriesTheUnitsTakenOff(t *testing.T) {
	for _, status := range []OrderStatus{OrderStatusApproved, OrderStatusInKitchen, OrderStatusOrderReady} {
		t.Run(string(status), func(t *testing.T) {
			business, bill, order := seedTicketChangeOrder(t, voidLineIDA, voidLineIDB)
			require.NoError(t, db.Model(order).Update("status", status).Error)
			got := captureTicketChanges(t)
			quantity := 1
			_, _, err := AdjustBillItem(bill.ID, voidLineIDA, "manager@example.com", &quantity, false, "")
			require.NoError(t, err)

			event := onlyBillEvent(t, bill.ID, BillHistoryEventItemQtyUpdated)
			assert.Equal(t, []OrderTicketChange{{
				BusinessID: business.ID, OrderID: order.ID, BillEventID: event.ID, Actor: "manager@example.com",
			}}, *got)
			assert.Equal(t, float64(order.ID), event.Details["order_id"])
			raw, err := json.Marshal(event.Details["order_items"])
			require.NoError(t, err)
			var lines []OrderItem
			require.NoError(t, json.Unmarshal(raw, &lines))
			require.Len(t, lines, 1)
			assert.Equal(t, voidLineIDA, lines[0].ID)
			assert.Equal(t, 1, lines[0].Quantity)
			assert.Equal(t, 10.0, lines[0].Subtotal)
			assert.Equal(t, "well done", lines[0].SpecialRequests)

			// The same quantity again changes nothing.
			_, _, err = AdjustBillItem(bill.ID, voidLineIDA, "manager@example.com", &quantity, false, "")
			require.NoError(t, err)
			assert.Len(t, *got, 1)
		})
	}
}

func TestOrderTicketChange_QuantityEditStaysSilent(t *testing.T) {
	for name, tc := range map[string]struct {
		status   OrderStatus
		quantity int
	}{
		"nothing sent yet": {OrderStatusPending, 1},
		"served":           {OrderStatusOrderDelivered, 1},
		"more of a dish":   {OrderStatusApproved, 3},
	} {
		t.Run(name, func(t *testing.T) {
			_, bill, order := seedTicketChangeOrder(t, voidLineIDA)
			require.NoError(t, db.Model(order).Update("status", tc.status).Error)
			got := captureTicketChanges(t)
			_, _, change, err := AdjustBillItemWithOrderChange(bill.ID, voidLineIDA, "manager@example.com", &tc.quantity, false, "")
			if name == "more of a dish" {
				require.ErrorIs(t, err, ErrOrderAlreadySent)
			} else {
				require.NoError(t, err)
			}
			assert.Empty(t, *got)
			if tc.status == OrderStatusPending {
				require.NotNil(t, change, "the order list still has to hear of it")
				assert.True(t, change.OrderWaiting)
				assert.Equal(t, order.ID, change.OrderID)
				return
			}
			assert.Nil(t, change)
		})
	}
}

func TestOrderTicketChange_RollbackDoesNotFire(t *testing.T) {
	_, bill, order := seedTicketChangeOrder(t, voidLineIDA, voidLineIDB)
	got := captureTicketChanges(t)
	// The event insert is the last write of both transactions.
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:fail_bill_event", func(tx *gorm.DB) {
		if tx.Statement.Table == "bill_history_events" {
			_ = tx.AddError(assert.AnError)
		}
	}))

	require.Error(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff@example.com", "guest left"))
	_, _, err := AdjustBillItem(bill.ID, voidLineIDA, "manager@example.com", nil, true, "wrong dish")
	require.Error(t, err)

	assert.Empty(t, *got)
	var reloaded Order
	require.NoError(t, db.First(&reloaded, order.ID).Error)
	assert.Equal(t, OrderStatusApproved, reloaded.Status)
}

func TestOrderTicketChange_NoPublisherIsSafe(t *testing.T) {
	_, _, order := seedTicketChangeOrder(t, voidLineIDA)
	previous := orderTicketChangePublisher
	SetOrderTicketChangePublisher(nil)
	t.Cleanup(func() { SetOrderTicketChangePublisher(previous) })
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff@example.com", "guest left"))
}
