package database

import (
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/money"
)

// The kitchen ticket is printed from the order, not from the bill. While an
// order waits for approval nothing has been sent yet, so a quantity changed on
// the bill is changed on the order as well. Afterwards the order stays as the
// kitchen got it.

// updateWaitingOrderQuantityTx gives a waiting order the quantities its bill
// lines have after staff edited one of them. Orders in any other state, and
// lines without an order, are left alone.
//
// The caller must hold the bill's row lock.
func updateWaitingOrderQuantityTx(tx *gorm.DB, billID uint, lines []BillItem, edited BillItem) error {
	if edited.OrderID == nil {
		return nil
	}
	var order Order
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, *edited.OrderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("failed to lock order for quantity change: %w", err)
	}
	if order.BillID != billID || order.Status != OrderStatusPending {
		return nil
	}
	items, err := parseOrderItemsSnapshot(order.Items)
	if err != nil {
		return err
	}
	changed := takeBillQuantities(items, linesOfOrder(lines, order.ID))
	if edited.ItemType == billItemTypeBundleItem {
		if i := findOrderLineForBillItem(items, edited); i >= 0 && items[i].Quantity != edited.Quantity {
			items[i].Quantity = edited.Quantity
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return saveOrderItemsTx(tx, &order, items)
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
