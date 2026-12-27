package database

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func stockLeft(t *testing.T, id uint) float64 {
	t.Helper()
	var item InventoryItem
	require.NoError(t, db.First(&item, id).Error)
	return item.CurrentQuantity
}

// Every unit goes back once: when it is taken off, or when the rest of the
// order is cancelled.
func TestLowerQuantityRestoresStockOnce(t *testing.T) {
	setupOrderTestDB(t)
	business, stockX, _ := seedVoidLineInventory(t)
	bill := helperBill(t, business, nil, 0)
	items := []OrderItem{{ID: voidLineIDA, MenuItemID: voidLineMenuA, MenuItemName: "Dish A", Quantity: 3, Price: 10, Subtotal: 30}}
	order := helperOrder(t, business, bill, items)
	approveOrderForVoid(t, order, items)
	attachOrderBillLines(t, bill, order, []BillItem{{
		ID: voidLineIDA, MenuItemID: voidLineMenuA, Name: "Dish A", Price: 10, Quantity: 3, Subtotal: 30, ItemType: "menu_item", OrderID: &order.ID,
	}})
	require.InDelta(t, 5.5, stockLeft(t, stockX.ID), 0.001)

	quantity := 1
	_, _, err := AdjustBillItem(bill.ID, voidLineIDA, "staff@example.com", &quantity, false, "")
	require.NoError(t, err)
	assert.Equal(t, 1, orderItemLines(t, order.ID)[0].Quantity)
	assert.InDelta(t, 8.5, stockLeft(t, stockX.ID), 0.001)

	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff@example.com", "guest left"))
	assert.InDelta(t, 10, stockLeft(t, stockX.ID), 0.001)
}

func TestLowerOrderQuantityScalesBundlesAndDiscounts(t *testing.T) {
	items := []OrderItem{
		{ID: "11111111-1111-4111-8111-111111111111", ItemType: "bundle", BundleOccurrenceID: "x", Quantity: 3, Subtotal: 45},
		{ID: "22222222-2222-4222-8222-222222222222", ItemType: "bundle_item", BundleOccurrenceID: "x", Quantity: 6},
		{ID: "33333333-3333-4333-8333-333333333333", ItemType: "bundle_item", BundleOccurrenceID: "y", Quantity: 4},
		{ID: "44444444-4444-4444-8444-444444444444", ItemType: "discount", Quantity: 1, Subtotal: -9},
	}
	before := BillItem{ID: items[0].ID, ItemType: "bundle", BundleOccurrenceID: "x", Quantity: 3, Subtotal: 45}
	edited := before
	edited.Quantity, edited.Subtotal = 1, 15
	discount := BillItem{ID: items[3].ID, ItemType: "discount", Quantity: 1, Subtotal: -3}

	removed := lowerOrderQuantity(items, []BillItem{edited, discount}, before, edited)
	assert.Equal(t, []int{1, 2, 4, 1}, []int{items[0].Quantity, items[1].Quantity, items[2].Quantity, items[3].Quantity})
	assert.Equal(t, -3.0, items[3].Subtotal)
	require.Len(t, removed, 2)
	assert.Equal(t, []int{2, 4}, []int{removed[0].Quantity, removed[1].Quantity})
	assert.Equal(t, 30.0, removed[0].Subtotal)
}

// Orders from 1.0.2 and before have text ids. Two equal dishes are told apart
// by the quantity the bill line had before the edit.
func TestLowerOrderQuantityMatchesOldLinesByTheOldQuantity(t *testing.T) {
	items := []OrderItem{
		{ID: "item-1", MenuItemID: "a", MenuItemName: "Dish A", Quantity: 1, Subtotal: 10},
		{ID: "item-2", MenuItemID: "a", MenuItemName: "Dish A", Quantity: 3, Subtotal: 30},
	}
	before := BillItem{ID: voidLineIDA, MenuItemID: "a", Name: "Dish A", Quantity: 3, Subtotal: 30}
	edited := before
	edited.Quantity, edited.Subtotal = 2, 20
	removed := lowerOrderQuantity(items, nil, before, edited)
	require.Len(t, removed, 1)
	assert.Equal(t, 1, removed[0].Quantity)
	assert.Equal(t, []int{1, 2}, []int{items[0].Quantity, items[1].Quantity})
}
