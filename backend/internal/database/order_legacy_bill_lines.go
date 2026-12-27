package database

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// "Create bill" in the dashboard makes two requests: the bill with its items,
// then the kitchen order for the same items. Since items_on_bill the order is
// linked to those lines. Up to 1.0.3 it was not, and approving it charged every
// item a second time. Orders like that still arrive from two places: rows
// written by 1.0.3, and tabs that still run the 1.0.3 dashboard. This file
// recognises them, and links them the first time the order is approved or
// cancelled or one of the bill's lines is changed. From then on they behave
// like any other order.
//
// An order belongs to lines already on its bill only when all of this holds:
//   - staff created it (guest checkout links its own lines when it orders);
//   - its request did not say the items are extra (items_on_bill: false);
//   - none of the bill's lines is linked to it;
//   - the lines are free (no order owns them) and were written together, in the
//     one instant a bill's items are stamped with;
//   - the order followed within billOrderFollowUp;
//   - the order and those lines hold the same dishes, options and quantities,
//     with nothing left over on either side, apart from edits the bill's
//     history records (see matchEditedBillLinesTx).
//
// Anything else is charged on approval, as before. A second order for the same
// dishes is therefore charged too: the lines of the first are no longer free.

// billOrderFollowUp bounds the gap between a bill's items and their order. The
// dashboard sends the second request as soon as the first one answers, and
// gives up on each after 30 seconds.
const billOrderFollowUp = 2 * time.Minute

// createdByStaff tells staff orders from those a guest placed at the table or
// for delivery.
func createdByStaff(order *Order) bool {
	return order.CreatedBy != "guest" && order.CreatedBy != createdByGuestDelivery
}

// createdByGuestDelivery is orders.created_by of a delivery that a guest ordered.
const createdByGuestDelivery = "guest_delivery"

// CreateOperatorOrderTx creates an order whose request does not say whether the
// bill already charges its items. It links the order when it is the follow-up
// of "Create bill" and otherwise leaves the items to be charged on approval.
//
// The caller must hold the bill's row lock.
func CreateOperatorOrderTx(tx *gorm.DB, order *Order, items []OrderItem) error {
	groups, err := freeBillLinesBeforeOrderTx(tx, order)
	if err != nil {
		return err
	}
	for _, group := range groups {
		orderItems, lines, ok := matchBillLines(items, group, nil)
		if !ok {
			continue
		}
		if err := CreateOrderTx(tx, order, orderItems); err != nil {
			return err
		}
		return linkFreeBillLinesTx(tx, order, lines)
	}
	return CreateOrderTx(tx, order, items)
}

// CreateExtraOrderTx creates an order whose request says the bill does not
// charge its items yet. The items remember it, so approval charges them even
// when they look like lines already on the bill.
func CreateExtraOrderTx(tx *gorm.DB, order *Order, items []OrderItem) error {
	for i := range items {
		items[i].NotOnBill = true
	}
	return CreateOrderTx(tx, order, items)
}

// linkWaitingOrdersTx links the waiting staff orders of a bill, and the order of
// a guest delivery, to the lines that already charge them, oldest first. Call it
// before changing or moving the bill's lines. It reports whether it linked any, in which case the bill's
// lines have to be read again. Only a bill with a line of no order costs a
// query.
//
// The caller must hold the bill's row lock and pass the bill's lines.
func linkWaitingOrdersTx(tx *gorm.DB, billID uint, lines []BillItem) (bool, error) {
	linked := map[uint]bool{}
	free := false
	for _, line := range lines {
		if line.OrderID == nil {
			free = true
		} else {
			linked[*line.OrderID] = true
		}
	}
	if !free {
		return false, nil
	}
	var waiting []uint
	if err := tx.Model(&Order{}).
		Where("bill_id = ? AND (status = ? OR (created_by = ? AND status <> ?))",
			billID, OrderStatusPending, createdByGuestDelivery, OrderStatusOrderCancelled).
		Order("id ASC").Pluck("id", &waiting).Error; err != nil {
		return false, fmt.Errorf("failed to load waiting orders of bill: %w", err)
	}
	changed := false
	for _, id := range waiting {
		if linked[id] {
			continue
		}
		var order Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, id).Error; err != nil {
			return false, fmt.Errorf("failed to lock waiting order: %w", err)
		}
		link := linkPendingOrderToBillLinesTx
		if order.CreatedBy == createdByGuestDelivery {
			link = linkDeliveryOrderToBillLinesTx
		} else if !createdByStaff(&order) || order.Status != OrderStatusPending {
			continue
		}
		items, err := parseOrderItemsSnapshot(order.Items)
		if err != nil {
			return false, err
		}
		_, ok, err := link(tx, &order, items)
		if err != nil {
			return false, err
		}
		changed = changed || ok
	}
	return changed, nil
}

// LinkOrdersFromBeforeLinks runs when the server starts. A bill that was open
// during the upgrade from 1.0.3 shows dishes without an order although their
// order waits, and offers to send them to the kitchen. This links them before
// anybody opens the bill. It returns how many bills it looked at.
func LinkOrdersFromBeforeLinks() (int, error) {
	var billIDs []uint
	if err := db.Raw(`SELECT DISTINCT orders.bill_id FROM orders
		JOIN bills ON bills.id = orders.bill_id AND bills.status IN ?
		JOIN bill_items ON bill_items.bill_id = orders.bill_id AND bill_items.order_id IS NULL
		WHERE orders.status = ? AND COALESCE(orders.created_by, '') NOT IN ? AND orders.items NOT LIKE ?
			AND NOT EXISTS (SELECT 1 FROM bill_items own WHERE own.bill_id = orders.bill_id AND own.order_id = orders.id)
		ORDER BY orders.bill_id`,
		activeBillStatusStrings(), OrderStatusPending, []string{"guest", createdByGuestDelivery}, `%"not_on_bill":true%`).
		Scan(&billIDs).Error; err != nil {
		return 0, fmt.Errorf("failed to find bills with unlinked orders: %w", err)
	}
	var failed []error
	for _, billID := range billIDs {
		if err := LinkOrdersOfBill(billID); err != nil {
			failed = append(failed, fmt.Errorf("bill %d: %w", billID, err))
		}
	}
	return len(billIDs), errors.Join(failed...)
}

// linkDeliveryOrderToBillLinesTx links the order of a guest delivery to the
// lines made from it. Up to 1.3.1 the checkout did not, although both have the
// same ids. A waiting order takes the quantities the bill has now; one that was
// accepted keeps what the kitchen was told, and later edits lower it.
//
// The caller must hold the row locks of the bill and the order.
func linkDeliveryOrderToBillLinesTx(tx *gorm.DB, order *Order, items []OrderItem) ([]OrderItem, bool, error) {
	var free []BillItem
	if err := tx.Where("bill_id = ? AND order_id IS NULL", order.BillID).
		Order("created_at ASC, id ASC").Find(&free).Error; err != nil {
		if isMissingBillItemsRelationError(err) {
			return items, false, nil
		}
		return items, false, fmt.Errorf("failed to load free bill lines: %w", err)
	}
	taken := make([]bool, len(items))
	lines := make([]BillItem, 0, len(free))
	for _, line := range free {
		i := findOrderLineForBillItem(items, line)
		if i < 0 || taken[i] {
			continue
		}
		taken[i] = true
		items[i].ID = line.ID
		line.BundleOccurrenceID = items[i].BundleOccurrenceID // not in bill_items
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return items, false, nil
	}
	if order.Status == OrderStatusPending {
		takeBillQuantities(items, lines)
	}
	if err := saveOrderItemsTx(tx, order, items); err != nil {
		return items, false, err
	}
	return items, true, linkFreeBillLinesTx(tx, order, lines)
}

// reloadBillLinesTx reads the lines of a locked bill again after orders were
// linked to them.
func reloadBillLinesTx(tx *gorm.DB, bill *Bill) ([]BillItem, error) {
	var row struct{ Items string }
	if err := tx.Model(&Bill{}).Select("items").Where("id = ?", bill.ID).Take(&row).Error; err != nil {
		return nil, fmt.Errorf("failed to reload linked bill: %w", err)
	}
	bill.Items = row.Items
	return parseBillSnapshotTx(tx, bill.ID, bill.Items)
}

// linkCancelledOrderTx links an order cancelled while it waited to the lines
// that charge it, so that cancelling takes them off the bill. An order that
// already has lines on the bill is left alone.
//
// The caller must hold the row locks of the bill and the order.
func linkCancelledOrderTx(tx *gorm.DB, order *Order) error {
	if order.BillID == 0 || !createdByStaff(order) {
		return nil
	}
	var own int64
	if err := tx.Model(&BillItem{}).Where("bill_id = ? AND order_id = ?", order.BillID, order.ID).Count(&own).Error; err != nil {
		if isMissingBillItemsRelationError(err) {
			return nil
		}
		return fmt.Errorf("failed to check bill lines of order: %w", err)
	}
	if own > 0 {
		return nil
	}
	items, err := parseOrderItemsSnapshot(order.Items)
	if err != nil {
		return err
	}
	_, _, err = linkPendingOrderToBillLinesTx(tx, order, items)
	return err
}

// linkPendingOrderToBillLinesTx links a pending order that is not linked to any
// bill line to the lines that already charge it. It returns the order's items
// as they are now, and false when the bill does not charge the order yet.
//
// The caller must hold the row locks of the bill and the order.
func linkPendingOrderToBillLinesTx(tx *gorm.DB, order *Order, items []OrderItem) ([]OrderItem, bool, error) {
	if slices.ContainsFunc(items, func(item OrderItem) bool { return item.NotOnBill }) {
		return items, false, nil
	}
	groups, err := freeBillLinesBeforeOrderTx(tx, order)
	if err != nil || len(groups) == 0 {
		return items, false, err
	}
	var orderItems []OrderItem
	var lines []BillItem
	matched := false
	for _, group := range groups {
		if orderItems, lines, matched = matchBillLines(items, group, nil); matched {
			break
		}
	}
	if !matched {
		orderItems, lines, matched, err = matchEditedBillLinesTx(tx, order, items, groups)
		if err != nil || !matched {
			return items, false, err
		}
	}

	if err := stampOrderItemsForPersist(tx, orderItems, order.BusinessID, order.CreatedAt); err != nil {
		return nil, false, err
	}
	if err := saveOrderItemsTx(tx, order, orderItems); err != nil {
		return nil, false, err
	}
	if err := linkFreeBillLinesTx(tx, order, lines); err != nil {
		return nil, false, err
	}
	return orderItems, true, nil
}

// freeBillLinesBeforeOrderTx returns the free lines written shortly before a
// staff order, grouped by the instant they were written, newest first.
func freeBillLinesBeforeOrderTx(tx *gorm.DB, order *Order) ([][]BillItem, error) {
	if !createdByStaff(order) {
		return nil, nil
	}
	var free []BillItem
	if err := tx.Where("bill_id = ? AND order_id IS NULL", order.BillID).
		Order("created_at DESC, id ASC").Find(&free).Error; err != nil {
		if isMissingBillItemsRelationError(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to load free bill lines: %w", err)
	}
	var groups [][]BillItem
	for _, line := range free {
		gap := order.CreatedAt.Sub(line.CreatedAt)
		if gap < 0 || gap > billOrderFollowUp {
			continue
		}
		if last := len(groups) - 1; last >= 0 && groups[last][0].CreatedAt.Equal(line.CreatedAt) {
			groups[last] = append(groups[last], line)
			continue
		}
		groups = append(groups, []BillItem{line})
	}
	return groups, nil
}

// matchBillLines reports whether an order and a group of lines written together
// are the same dishes. voided counts, by name, the dishes that history says
// were taken off the bill; those come off the order too, as they do when a
// linked line is voided. It returns the order's items and the lines to link.
func matchBillLines(items []OrderItem, group []BillItem, voided map[string]int) ([]OrderItem, []BillItem, bool) {
	orderItems, claimed, missing := claimBillLines(items, group)
	if len(orderItems) == 0 || len(claimed) != len(group) {
		return nil, nil, false
	}
	gone := map[string]bool{} // voided bundles; their components went with them
	for _, item := range missing {
		if item.ItemType == billItemTypeDiscount ||
			item.ItemType == billItemTypeBundleItem && gone[item.BundleOccurrenceID] {
			continue
		}
		if voided[item.MenuItemName] == 0 {
			return nil, nil, false
		}
		voided[item.MenuItemName]--
		if item.ItemType == billItemTypeBundle {
			gone[item.BundleOccurrenceID] = true
		}
	}
	lines := make([]BillItem, 0, len(claimed))
	for n, i := range claimed {
		line := group[i]
		// claimed runs parallel to orderItems. 1.0.3 lost the bundle link of
		// these lines, so they take the order's.
		line.BundleOccurrenceID = orderItems[n].BundleOccurrenceID
		lines = append(lines, line)
	}
	return orderItems, lines, true
}

// matchEditedBillLinesTx matches lines that were changed between the order and
// its approval, using only what the bill's history proves: a quantity change is
// compared by the quantity the line started with, and a missing dish needs its
// own void event. The bill keeps the edited lines and totals as they are, and
// the order takes over their quantities.
func matchEditedBillLinesTx(tx *gorm.DB, order *Order, items []OrderItem, groups [][]BillItem) ([]OrderItem, []BillItem, bool, error) {
	var events []BillHistoryEvent
	if err := tx.Where("bill_id = ? AND event_type IN ?", order.BillID,
		[]string{BillHistoryEventItemVoided, BillHistoryEventItemQtyUpdated}).
		Order("id ASC").Find(&events).Error; err != nil {
		return nil, nil, false, fmt.Errorf("failed to load bill line edits: %w", err)
	}
	if len(events) == 0 {
		return nil, nil, false, nil
	}
	firstQuantity := map[string]int{}
	for _, event := range events {
		if event.EventType != BillHistoryEventItemQtyUpdated {
			continue
		}
		if _, seen := firstQuantity[event.BillItemID]; seen {
			continue
		}
		if before, ok := event.Details["quantity_before"].(float64); ok {
			firstQuantity[event.BillItemID] = int(before)
		}
	}
	for _, group := range groups {
		original := slices.Clone(group)
		for i := range original {
			if quantity, ok := firstQuantity[original[i].ID]; ok {
				original[i].Quantity = quantity
			}
		}
		voided := map[string]int{}
		for _, event := range events {
			// A void that already changed a kitchen order was another order's dish.
			_, ofOrder := event.Details["order_id"]
			if event.EventType == BillHistoryEventItemVoided && !ofOrder && !event.CreatedAt.Before(group[0].CreatedAt) {
				voided[event.ItemName]++
			}
		}
		if orderItems, lines, ok := matchBillLines(items, original, voided); ok {
			takeBillQuantities(orderItems, group)
			return orderItems, lines, true, nil
		}
	}
	return nil, nil, false, nil
}

// linkFreeBillLinesTx links lines read from bill_items. The snapshot is written
// from bill_items as well: 1.0.3 gave the two different line ids.
func linkFreeBillLinesTx(tx *gorm.DB, order *Order, lines []BillItem) error {
	var row struct{ Items string }
	if err := tx.Model(&Bill{}).Select("items").Where("id = ?", order.BillID).Take(&row).Error; err != nil {
		return fmt.Errorf("failed to load bill lines for order: %w", err)
	}
	billItems, err := billItemsForBillSnapshotConn(tx, order.BillID, row.Items)
	if err != nil {
		return fmt.Errorf("failed to load bill lines for order: %w", err)
	}
	return linkBillLinesTx(tx, order.BillID, order.ID, billItems, lines)
}
