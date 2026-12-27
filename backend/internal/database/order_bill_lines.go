package database

import (
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrOrderLinesNotOnBill means an order that claims lines already charged on
// its bill found no free line for one of its dishes: the line is on another
// order already, or the bill was edited in between.
var ErrOrderLinesNotOnBill = errors.New("order lines are not free on the bill")

// CreateOrderForBilledLinesTx creates the kitchen order for lines the bill
// already charges, and links those lines to it. Linking does two things:
// approval sees them as billed and does not add them a second time, and a line
// can only ever be claimed by one order, whatever request id the caller sends.
//
// An order from before lines were linked can still own them. It gets them first,
// so that a second order cannot take them and send the kitchen the dish again.
//
// The caller must hold the bill's row lock.
func CreateOrderForBilledLinesTx(tx *gorm.DB, order *Order, items []OrderItem) error {
	if err := linkOrdersOfBillTx(tx, order.BillID); err != nil {
		return err
	}
	return CreateOrderForNewBillTx(tx, order, items)
}

// LinkOrdersOfBill gives the orders of a bill from before lines were linked the
// lines that charge them. After CreateOrderForBilledLinesTx refused, it keeps
// what that found, so the bill stops offering those dishes.
func LinkOrdersOfBill(billID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&bill, billID).Error; err != nil {
			return fmt.Errorf("failed to lock bill to link its orders: %w", err)
		}
		return linkOrdersOfBillTx(tx, billID)
	})
}

// linkOrdersOfBillTx is linkWaitingOrdersTx for a caller that has not read the
// bill's lines. The caller must hold the bill's row lock.
func linkOrdersOfBillTx(tx *gorm.DB, billID uint) error {
	var row struct{ Items string }
	if err := tx.Model(&Bill{}).Select("items").Where("id = ?", billID).Take(&row).Error; err != nil {
		return fmt.Errorf("failed to load bill lines to link orders: %w", err)
	}
	lines, err := parseBillSnapshotTx(tx, billID, row.Items)
	if err != nil {
		return fmt.Errorf("failed to parse bill lines to link orders: %w", err)
	}
	_, err = linkWaitingOrdersTx(tx, billID, lines)
	return err
}

// CreateOrderForNewBillTx is CreateOrderForBilledLinesTx for a bill that the
// same transaction created: no other order can own its lines.
func CreateOrderForNewBillTx(tx *gorm.DB, order *Order, items []OrderItem) error {
	var row struct{ Items string }
	if err := tx.Model(&Bill{}).Select("items").Where("id = ?", order.BillID).Take(&row).Error; err != nil {
		return fmt.Errorf("failed to load bill lines for order: %w", err)
	}
	billItems, err := parseBillSnapshotTx(tx, order.BillID, row.Items)
	if err != nil {
		return fmt.Errorf("failed to parse bill lines for order: %w", err)
	}

	orderItems, claimed, missing := claimBillLines(items, billItems)
	if len(missing) > 0 || len(orderItems) == 0 {
		return ErrOrderLinesNotOnBill
	}
	if err := CreateOrderTx(tx, order, orderItems); err != nil {
		return err
	}

	lines := make([]BillItem, 0, len(claimed))
	for _, i := range claimed {
		lines = append(lines, billItems[i])
	}
	return linkBillLinesTx(tx, order.BillID, order.ID, billItems, lines)
}

// AddOrderLinesToNewBillTx stores the lines of a bill that the same transaction
// created without any, linked to the order that asks the kitchen for them. The
// bill already has the totals of the lines.
func AddOrderLinesToNewBillTx(tx *gorm.DB, bill *Bill, orderID uint, lines []BillItem) error {
	for i := range lines {
		lines[i].BillID = bill.ID
		lines[i].OrderID = &orderID
	}
	snapshot, err := json.Marshal(lines)
	if err != nil {
		return fmt.Errorf("failed to marshal the lines of a new bill: %w", err)
	}
	bill.Items = string(snapshot)
	if err := tx.Model(&Bill{}).Where("id = ?", bill.ID).UpdateColumn("items", bill.Items).Error; err != nil {
		return fmt.Errorf("failed to save the lines of a new bill: %w", err)
	}
	if len(lines) == 0 {
		return nil
	}
	if err := tx.Create(&lines).Error; err != nil {
		return fmt.Errorf("failed to create bill items relation: %w", err)
	}
	return nil
}

// linkBillLinesTx stamps the order on lines in bill_items and in the bill's
// snapshot, which is written from billItems. Money does not change.
func linkBillLinesTx(tx *gorm.DB, billID, orderID uint, billItems, lines []BillItem) error {
	byID := make(map[string]BillItem, len(lines))
	ids := make([]string, 0, len(lines))
	for _, line := range lines {
		byID[line.ID] = line
		ids = append(ids, line.ID)
	}
	for i := range billItems {
		if line, ok := byID[billItems[i].ID]; ok {
			billItems[i].OrderID = &orderID
			billItems[i].BundleOccurrenceID = line.BundleOccurrenceID
		}
	}
	linked := tx.Model(&BillItem{}).
		Where("bill_id = ? AND id IN ? AND order_id IS NULL", billID, ids).
		Update("order_id", orderID)
	if linked.Error != nil {
		return fmt.Errorf("failed to link bill lines to order: %w", linked.Error)
	}
	if linked.RowsAffected != int64(len(ids)) {
		return ErrOrderLinesNotOnBill
	}
	snapshot, err := json.Marshal(billItems)
	if err != nil {
		return fmt.Errorf("failed to marshal linked bill lines: %w", err)
	}
	if err := tx.Model(&Bill{}).Where("id = ?", billID).Update("items", string(snapshot)).Error; err != nil {
		return fmt.Errorf("failed to save linked bill lines: %w", err)
	}
	return nil
}

// claimBillLines pairs every dish of an order with a bill line that no order
// owns. The order line takes over the bill line's id, bundle occurrence and
// money, because later voids and cancels match the two by id. Discounts come
// from the bill: an offer may have started or ended since it was created.
// Dishes without a free line are returned as missing, and claimed holds the
// indexes of the paired lines.
func claimBillLines(items []OrderItem, billItems []BillItem) (out []OrderItem, claimed []int, missing []OrderItem) {
	claimed = make([]int, 0, len(billItems))
	taken := make([]bool, len(billItems))
	out = make([]OrderItem, 0, len(items))
	for _, item := range items {
		if item.ItemType == billItemTypeDiscount {
			continue
		}
		match := -1
		for i, line := range billItems {
			line.BundleOccurrenceID = item.BundleOccurrenceID // random per pricing run
			if !taken[i] && line.OrderID == nil && line.Quantity == item.Quantity && sameOrderedDish(item, line) &&
				sameOptionalID(item.ParentBundleID, line.ParentBundleID) {
				match = i
				break
			}
		}
		if match < 0 {
			missing = append(missing, item)
			continue
		}
		taken[match] = true
		claimed = append(claimed, match)
		line := billItems[match]
		item.ID = line.ID
		if line.BundleOccurrenceID != "" {
			item.BundleOccurrenceID = line.BundleOccurrenceID
		}
		item.Price = line.Price
		item.Options = line.Options
		item.Subtotal = line.Subtotal
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, nil, missing
	}
	for i, line := range billItems {
		if line.ItemType != billItemTypeDiscount || line.OrderID != nil {
			continue
		}
		claimed = append(claimed, i)
		out = append(out, OrderItem{
			ID: line.ID, ItemType: line.ItemType, MenuItemID: line.MenuItemID,
			MenuItemName: line.Name, Quantity: line.Quantity, Price: line.Price,
			Options: line.Options, Subtotal: line.Subtotal, SourceOfferID: line.SourceOfferID,
			DiscountTerms: line.DiscountTerms,
		})
	}
	return out, claimed, missing
}

// sameOptionalID compares two optional references. For claimBillLines it keeps
// a component with its own bundle when two bundles on the order share a dish.
func sameOptionalID(a, b *uint) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
