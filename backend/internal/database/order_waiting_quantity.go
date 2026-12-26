package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/money"
)

// The kitchen works from the order, not from the bill, so a quantity changed on
// the bill has to reach the order as well. While the order waits for approval
// nothing has been sent, and it simply takes the bill's quantities. Once the
// kitchen has it, only a lower quantity counts: the units taken off are not
// cooked, their stock goes back and the kitchen gets a change ticket. More of a
// dish is a new order, so raising the quantity is refused: the guests would pay
// for units that nobody cooks. Food that was served stays on its order.

// ErrOrderAlreadySent is returned for a higher quantity on a bill line whose
// order no longer waits for approval.
var ErrOrderAlreadySent = errors.New("the kitchen already has this order")

// orderQuantityChange says what a quantity edit on the bill did to the order.
type orderQuantityChange struct {
	changed bool
	// waiting is true when the kitchen has not been sent the order yet.
	waiting bool
	// removed holds the lines of an order in the kitchen with the units taken
	// off as their quantity.
	removed []OrderItem
}

// updateOrderQuantityTx brings the order of a bill line in step with the bill
// after staff edited the line's quantity. Lines without an order are left alone.
//
// The caller must hold the bill's row lock.
func updateOrderQuantityTx(tx *gorm.DB, billID uint, lines []BillItem, before, edited BillItem, actor string) (orderQuantityChange, error) {
	var none orderQuantityChange
	// A discount row is money only; the kitchen never works on it.
	if edited.OrderID == nil || edited.ItemType == billItemTypeDiscount {
		return none, nil
	}
	var order Order
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, *edited.OrderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return none, nil
		}
		return none, fmt.Errorf("failed to lock order for quantity change: %w", err)
	}
	if order.BillID != billID {
		return none, nil
	}
	if order.Status != OrderStatusPending && edited.Quantity > before.Quantity {
		return none, ErrOrderAlreadySent
	}
	items, err := parseOrderItemsSnapshot(order.Items)
	if err != nil {
		return none, err
	}
	var change orderQuantityChange
	switch order.Status {
	case OrderStatusPending:
		change.waiting = true
		change.changed = takeBillQuantities(items, linesOfOrder(lines, order.ID))
		if edited.ItemType == billItemTypeBundleItem {
			if i := findOrderLineForBillItem(items, edited); i >= 0 && items[i].Quantity != edited.Quantity {
				items[i].Quantity = edited.Quantity
				change.changed = true
			}
		}
	case OrderStatusApproved, OrderStatusInKitchen, OrderStatusOrderReady:
		change.removed = lowerOrderQuantity(items, linesOfOrder(lines, order.ID), before, edited)
		change.changed = len(change.removed) > 0
	}
	if !change.changed {
		return none, nil
	}
	if err := saveOrderItemsTx(tx, &order, items); err != nil {
		return none, err
	}
	for _, item := range change.removed {
		if err := restoreOrderItemStockTx(tx, &order, item, actor); err != nil {
			return none, err
		}
	}
	return change, nil
}

// lowerOrderQuantity lowers the order line of a bill line that staff edited,
// and with a bundle its dishes, to what the bill has now. It returns the lines
// with the units taken off as their quantity, or nil when the order already has
// no more than the bill.
func lowerOrderQuantity(items []OrderItem, lines []BillItem, before, edited BillItem) []OrderItem {
	i := findOrderLineForBillItem(items, before)
	if i < 0 || edited.Quantity >= items[i].Quantity {
		return nil
	}
	was := slices.Clone(items)
	items[i].Quantity = edited.Quantity
	items[i].Subtotal = edited.Subtotal
	if items[i].ItemType == billItemTypeBundle && items[i].BundleOccurrenceID != "" {
		for j := range items {
			if items[j].ItemType == billItemTypeBundleItem && items[j].BundleOccurrenceID == items[i].BundleOccurrenceID {
				items[j].Quantity = scaleQuantity(items[j].Quantity, was[i].Quantity, edited.Quantity)
			}
		}
	}
	// Discounts follow the dish, so the order shows the money the bill has.
	takeBillQuantities(items, slices.DeleteFunc(slices.Clone(lines), func(line BillItem) bool {
		return line.ItemType != billItemTypeDiscount
	}))

	var removed []OrderItem
	for j, item := range items {
		if item.ItemType == billItemTypeDiscount || item.Quantity >= was[j].Quantity {
			continue
		}
		item.Quantity = was[j].Quantity - item.Quantity
		item.Subtotal = money.MajorFromCents(money.CentsFromMajor(was[j].Subtotal) - money.CentsFromMajor(item.Subtotal))
		removed = append(removed, item)
	}
	return removed
}

func saveOrderItemsTx(tx *gorm.DB, order *Order, items []OrderItem) error {
	raw, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("failed to marshal order items: %w", err)
	}
	order.Items = string(raw)
	if err := tx.Model(&Order{}).Where("id = ?", order.ID).Update("items", order.Items).Error; err != nil {
		return fmt.Errorf("failed to save order items: %w", err)
	}
	return nil
}

func linesOfOrder(lines []BillItem, orderID uint) []BillItem {
	var own []BillItem
	for _, line := range lines {
		if line.OrderID != nil && *line.OrderID == orderID {
			own = append(own, line)
		}
	}
	return own
}

// takeBillQuantities copies quantity and money from the bill lines of an order
// to the order's lines and reports whether anything changed. The dishes of a
// bundle follow the bundle.
func takeBillQuantities(items []OrderItem, lines []BillItem) bool {
	changed := false
	for _, line := range lines {
		if line.ItemType == billItemTypeBundleItem {
			continue
		}
		i := findOrderLineForBillItem(items, line)
		if i < 0 {
			continue
		}
		before := items[i].Quantity
		if before == line.Quantity && money.CentsFromMajor(items[i].Subtotal) == money.CentsFromMajor(line.Subtotal) {
			continue
		}
		changed = true
		items[i].Quantity = line.Quantity
		items[i].Subtotal = line.Subtotal
		if line.ItemType != billItemTypeBundle || items[i].BundleOccurrenceID == "" {
			continue
		}
		for j := range items {
			if items[j].ItemType == billItemTypeBundleItem && items[j].BundleOccurrenceID == items[i].BundleOccurrenceID {
				items[j].Quantity = scaleQuantity(items[j].Quantity, before, line.Quantity)
			}
		}
	}
	return changed
}

// scaleBundleComponents changes the component rows of a bundle whose quantity
// went from before to bundle.Quantity.
func scaleBundleComponents(items []BillItem, bundle BillItem, before int) {
	if bundle.ItemType != billItemTypeBundle || bundle.BundleOccurrenceID == "" {
		return
	}
	for i := range items {
		if items[i].ItemType == billItemTypeBundleItem && items[i].BundleOccurrenceID == bundle.BundleOccurrenceID {
			items[i].Quantity = scaleQuantity(items[i].Quantity, before, bundle.Quantity)
		}
	}
}

// scaleQuantity rounds up, so an odd leftover never makes the kitchen cook too
// little.
func scaleQuantity(quantity, before, after int) int {
	if before <= 0 {
		return quantity
	}
	return (quantity*after + before - 1) / before
}
