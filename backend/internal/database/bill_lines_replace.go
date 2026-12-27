package database

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/money"
)

// ErrBillLineDish is returned when a new list of lines sells another dish under
// the id of a line that belongs to an order: the kitchen would cook one dish
// and the guests pay for another.
var ErrBillLineDish = errors.New("a line of an order keeps its dish")

// ErrBillOrderLeftOut is returned when a new list of lines has none of the
// dishes of an order, and the client did not say which bill it read. The order
// may be one it never saw, so its dishes are not taken off the bill.
var ErrBillOrderLeftOut = errors.New("the list leaves out a whole order")

// BillLinesReplacement is a whole new list of lines for a bill.
type BillLinesReplacement struct {
	Business *Business
	Actor    string
	Limit    BillReductionLimit
	// ReadAt is the updated_at of the bill that the lines were made from. It is
	// zero when the client did not send it.
	ReadAt time.Time
	// Lines must have positive quantities and no id twice. It is not changed.
	Lines []BillItem
	// BelowMenuPrice reports whether a line that is new or cheaper costs less
	// than the menu says. It is asked only for a caller with a limit.
	BelowMenuPrice func(current, next []BillItem) bool
}

// ReplaceBillLines puts a new list of lines on a bill that the caller read with
// GetBillByID. It does what editing the lines one by one does: discounts follow
// their dishes, the orders follow the bill and the kitchen hears of what is no
// longer cooked. What a line belongs to (its order, bundle and offer) comes from
// the bill, never from the request.
//
// It returns the changed orders, and ErrBillStale when the bill changed since
// loaded was read or since change.ReadAt. Without ReadAt it refuses the two
// lists that would undo what others did: one that brings back a line that is
// gone (ErrBillStale) and one that leaves out a whole order
// (ErrBillOrderLeftOut).
func ReplaceBillLines(loaded *Bill, change BillLinesReplacement) (*Bill, []BillItem, []OrderTicketChange, error) {
	expected := loaded.Items
	if loaded.loadedItemsRaw != nil {
		expected = *loaded.loadedItemsRaw
	}
	var (
		bill          Bill
		items         []BillItem
		ticketChanges []OrderTicketChange
	)
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, loaded.ID).Error; err != nil {
			return fmt.Errorf("failed to load bill for new lines: %w", err)
		}
		if bill.Status != BillStatusOpen {
			return ErrBillNotPayable
		}
		if bill.Items != expected {
			return ErrBillStale
		}
		// Postgres keeps microseconds, and an answer can carry nanoseconds.
		if !change.ReadAt.IsZero() && bill.UpdatedAt.Sub(change.ReadAt).Abs() > time.Microsecond {
			return ErrBillStale
		}
		current, err := billItemsForBillSnapshotConn(tx, bill.ID, bill.Items)
		if err != nil {
			return fmt.Errorf("failed to parse bill items: %w", err)
		}
		next, err := adoptStoredLines(current, change.Lines)
		if err != nil {
			return err
		}
		if freeLineChanged(current, next) {
			// An order from before lines were linked can still own them.
			linked, err := linkWaitingOrdersTx(tx, bill.ID, current)
			if err != nil {
				return err
			}
			if linked {
				if current, err = reloadBillLinesTx(tx, &bill); err != nil {
					return err
				}
				if next, err = adoptStoredLines(current, change.Lines); err != nil {
					return err
				}
			}
		}

		if change.ReadAt.IsZero() {
			if err := checkNothingUndoneTx(tx, bill.ID, current, change.Lines); err != nil {
				return err
			}
		}

		if err := change.Limit.CheckLinesReplaced(tx, &bill, current, next); err != nil {
			return err
		}
		if change.Limit != ReductionUnlimited {
			keepStoredDiscounts(next, current)
			if change.BelowMenuPrice(current, next) {
				return ErrReductionNeedsManager
			}
		}

		next = bundlesWithTheirDishes(current, next)
		currency := change.Business.DefaultCurrency
		if next, err = discountsAfterReplacingTx(tx, bill.BusinessID, currency, current, next); err != nil {
			return err
		}
		beforeSubtotal, beforeTotal := bill.Subtotal, bill.TotalAmount
		if err := ApplyBillTotals(tx, &bill, next, change.Business); err != nil {
			return err
		}

		events, changes, err := ordersAfterReplacingTx(tx, &bill, current, next, change.Actor)
		if err != nil {
			return err
		}
		if err := updateBillTx(tx, &bill, next); err != nil {
			return err
		}
		if slices.ContainsFunc(changes, func(c orderLineChange) bool { return c.ticket.OrderCancelled }) {
			if err := SettleBillAfterCancelTx(tx, bill.ID); err != nil {
				return err
			}
			if err := tx.First(&bill, bill.ID).Error; err != nil {
				return fmt.Errorf("failed to reload bill after cancelling its order: %w", err)
			}
			if next, err = parseBillSnapshotTx(tx, bill.ID, bill.Items); err != nil {
				return err
			}
		}
		if err := keepRoomForUSDCTx(tx, &bill, beforeTotal, time.Now()); err != nil {
			return err
		}
		if err := change.Limit.checkDiscountsCovered(current, next); err != nil {
			return err
		}

		events = append(events, BillHistoryEvent{
			BillID:     bill.ID,
			BusinessID: bill.BusinessID,
			EventType:  BillHistoryEventBillUpdated,
			Actor:      change.Actor,
			Details: map[string]interface{}{
				"items_before": CountDishLines(current),
				"items_after":  CountDishLines(next),
				// Money keys are dollars (same contract as CreateBill/CloseBill).
				"subtotal_before": money.MajorFromCents(beforeSubtotal),
				"subtotal_after":  money.MajorFromCents(bill.Subtotal),
				"total_before":    money.MajorFromCents(beforeTotal),
				"total_after":     money.MajorFromCents(bill.TotalAmount),
			},
		})
		if err := createBillHistoryEventsTx(tx, &bill, events); err != nil {
			return err
		}
		for _, c := range changes {
			c.ticket.BillEventID = events[c.event].ID
			ticketChanges = append(ticketChanges, c.ticket)
		}
		items = next
		return nil
	})
	if err != nil {
		return nil, nil, nil, PauseUSDCAfterRefusal(err, change.Actor)
	}
	for _, ticket := range ticketChanges {
		if !ticket.OrderWaiting {
			notifyOrderTicketChanged(ticket)
		}
	}
	return &bill, items, ticketChanges, nil
}

func linesByID(items []BillItem) map[string]BillItem {
	byID := make(map[string]BillItem, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	return byID
}

// checkNothingUndoneTx refuses a list of lines from a client that did not say
// which bill it read, when the list can only come from an older one.
func checkNothingUndoneTx(tx *gorm.DB, billID uint, current, requested []BillItem) error {
	after := linesByID(requested)
	kept := map[uint]bool{}
	for _, line := range current {
		if line.OrderID == nil || line.ItemType == billItemTypeDiscount {
			continue
		}
		_, listed := after[line.ID]
		kept[*line.OrderID] = kept[*line.OrderID] || listed
	}
	for _, some := range kept {
		if !some {
			return ErrBillOrderLeftOut
		}
	}

	stored := linesByID(current)
	var unknown []string
	for _, line := range requested {
		// Any other id is not one that a line of a bill ever had.
		if _, known := stored[line.ID]; !known && uuid.Validate(line.ID) == nil {
			unknown = append(unknown, line.ID)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	var voided int64
	if err := tx.Model(&BillHistoryEvent{}).
		Where("bill_id = ? AND event_type = ? AND bill_item_id IN ?", billID, BillHistoryEventItemVoided, unknown).
		Count(&voided).Error; err != nil {
		return fmt.Errorf("failed to look for removed lines: %w", err)
	}
	if voided > 0 {
		return ErrBillStale
	}
	// A cancelled order keeps its dishes, under the ids its lines had.
	var tickets []string
	if err := tx.Model(&Order{}).Where("bill_id = ?", billID).Pluck("items", &tickets).Error; err != nil {
		return fmt.Errorf("failed to look for lines of cancelled orders: %w", err)
	}
	for _, ticket := range tickets {
		dishes, err := parseOrderItemsSnapshot(ticket)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(dishes, func(dish OrderItem) bool { return slices.Contains(unknown, dish.ID) }) {
			return ErrBillStale
		}
	}
	return nil
}

// adoptStoredLines copies the requested lines, gives the ones the bill already
// has what they belong to, and computes their money.
func adoptStoredLines(current, requested []BillItem) ([]BillItem, error) {
	stored := linesByID(current)
	next := slices.Clone(requested)
	for i := range next {
		line := &next[i]
		was, known := stored[line.ID]
		if !known {
			line.OrderID = nil
			line.DiscountGroup = ""
			NormalizeBillItemLineMoney(line)
			continue
		}
		if line.MenuItemID == "" {
			line.MenuItemID = was.MenuItemID
		}
		if line.Options == nil {
			line.Options = was.Options
		}
		if was.OrderID != nil {
			sameOptions := slices.EqualFunc(line.Options, was.Options, func(a, b MenuItemOption) bool { return a.ID == b.ID && a.Name == b.Name })
			if line.MenuItemID != was.MenuItemID || !sameOptions {
				return nil, ErrBillLineDish
			}
			line.Name = was.Name
		}
		line.OrderID = was.OrderID
		line.ItemType = was.ItemType
		line.BundleID = was.BundleID
		line.ParentBundleID = was.ParentBundleID
		line.SourceOfferID = was.SourceOfferID
		line.BundleOccurrenceID = was.BundleOccurrenceID
		line.DiscountGroup = was.DiscountGroup
		line.CreatedAt = was.CreatedAt
		NormalizeBillItemLineMoney(line)
	}
	KeepStoredDiscountTerms(next, current)
	return next, nil
}

func sameQuantityAndMoney(a, b BillItem) bool {
	return a.Quantity == b.Quantity && money.CentsFromMajor(a.Subtotal) == money.CentsFromMajor(b.Subtotal)
}

// freeLineChanged reports whether a line that has no order is gone or edited.
func freeLineChanged(current, next []BillItem) bool {
	after := linesByID(next)
	return slices.ContainsFunc(current, func(was BillItem) bool {
		if was.OrderID != nil || was.ItemType == billItemTypeDiscount {
			return false
		}
		line, kept := after[was.ID]
		return !kept || !sameQuantityAndMoney(was, line)
	})
}

// keepStoredDiscounts puts the stored money on the discounts that a request
// sends back. A caller with a limit does not decide what a discount is worth.
func keepStoredDiscounts(next, current []BillItem) {
	stored := linesByID(current)
	for i := range next {
		if was, known := stored[next[i].ID]; known && was.ItemType == billItemTypeDiscount {
			next[i].Price, next[i].Quantity, next[i].Subtotal = was.Price, was.Quantity, was.Subtotal
		}
	}
}

// bundlesWithTheirDishes makes the dishes of a bundle follow it when it is gone
// or its quantity changed.
func bundlesWithTheirDishes(current, next []BillItem) []BillItem {
	after := linesByID(next)
	for _, bundle := range current {
		if bundle.ItemType != billItemTypeBundle || bundle.BundleOccurrenceID == "" {
			continue
		}
		line, kept := after[bundle.ID]
		if !kept {
			next = withoutBundleComponents(next, bundle)
			continue
		}
		if line.Quantity == bundle.Quantity {
			continue
		}
		stored := linesByID(current)
		for i := range next {
			if was, known := stored[next[i].ID]; known && was.ItemType == billItemTypeBundleItem && was.BundleOccurrenceID == bundle.BundleOccurrenceID {
				next[i].Quantity = was.Quantity
			}
		}
		scaleBundleComponents(next, line, bundle.Quantity)
	}
	return next
}

// discountsAfterReplacingTx derives the discounts again wherever the dishes
// they were given on changed. An amount that the request itself changed stays.
func discountsAfterReplacingTx(tx *gorm.DB, businessID uint, currency string, current, next []BillItem) ([]BillItem, error) {
	after, stored := linesByID(next), linesByID(current)
	chosen := map[string]BillItem{}
	for _, line := range next {
		if line.ItemType != billItemTypeDiscount {
			continue
		}
		if was, known := stored[line.ID]; !known || !sameQuantityAndMoney(was, line) {
			chosen[line.ID] = line
		}
	}
	done := map[billDiscountCohort]bool{}
	for _, was := range current {
		cohort := billDiscountCohortOf(&was)
		if done[cohort] || !billLineIsDiscountBasis(&was) {
			continue
		}
		if line, kept := after[was.ID]; kept && sameQuantityAndMoney(was, line) {
			continue
		}
		done[cohort] = true
		var err error
		if next, err = recomputeBillOfferDiscountsTx(tx, businessID, currency, current, next, was); err != nil {
			return nil, err
		}
	}
	for i := range next {
		if line, ok := chosen[next[i].ID]; ok {
			next[i] = line
		}
	}
	return next, nil
}

// orderLineChange is what one line did to its order. event is the index of its
// history event.
type orderLineChange struct {
	ticket OrderTicketChange
	event  int
}

// ordersAfterReplacingTx brings the orders in step with the new lines. It
// returns one event for each line that is gone or has another quantity.
func ordersAfterReplacingTx(tx *gorm.DB, bill *Bill, current, next []BillItem, actor string) ([]BillHistoryEvent, []orderLineChange, error) {
	var (
		events  []BillHistoryEvent
		changes []orderLineChange
	)
	record := func(line BillItem, eventType string, details map[string]interface{}, ticket *OrderTicketChange) {
		if ticket != nil {
			ticket.BusinessID, ticket.OrderID, ticket.Actor = bill.BusinessID, *line.OrderID, actor
			changes = append(changes, orderLineChange{ticket: *ticket, event: len(events)})
		}
		events = append(events, BillHistoryEvent{
			BillID: bill.ID, BusinessID: bill.BusinessID, EventType: eventType, Actor: actor,
			BillItemID: line.ID, ItemName: line.Name, Details: details,
		})
	}
	after := linesByID(next)
	goneBundles := map[string]bool{}
	for _, was := range current {
		if _, kept := after[was.ID]; !kept && was.ItemType == billItemTypeBundle && was.BundleOccurrenceID != "" {
			goneBundles[was.BundleOccurrenceID] = true
		}
	}
	if err := lockOrdersOfChangedLinesTx(tx, bill.BusinessID, current, after); err != nil {
		return nil, nil, err
	}
	for _, was := range current {
		if was.ItemType == billItemTypeDiscount || was.ItemType == billItemTypeBundleItem && goneBundles[was.BundleOccurrenceID] {
			continue
		}
		line, kept := after[was.ID]
		if !kept {
			removed, cancelled, err := detachVoidedOrderLineTx(tx, bill, was, actor)
			if err != nil {
				return nil, nil, err
			}
			details := map[string]interface{}{"quantity": was.Quantity, "unit_price": was.Price, "subtotal": was.Subtotal}
			var ticket *OrderTicketChange
			if len(removed) > 0 {
				details["order_id"], details["order_items"], details["order_cancelled"] = *was.OrderID, removed, cancelled
				ticket = &OrderTicketChange{OrderCancelled: cancelled}
			}
			record(was, BillHistoryEventItemVoided, details, ticket)
			continue
		}
		if sameQuantityAndMoney(was, line) {
			continue
		}
		if was.ItemType == billItemTypeBundleItem && bundleQuantityChanged(current, after, was) {
			continue // the bundle's own line takes its dishes along
		}
		change, err := updateOrderQuantityTx(tx, bill.ID, next, was, line, actor)
		if err != nil {
			return nil, nil, err
		}
		if was.Quantity == line.Quantity && !change.changed {
			continue
		}
		details := map[string]interface{}{
			"quantity_before": was.Quantity, "quantity_after": line.Quantity, "unit_price": line.Price,
			"line_subtotal_before": was.Subtotal, "line_subtotal_after": line.Subtotal,
		}
		var ticket *OrderTicketChange
		if change.changed {
			ticket = &OrderTicketChange{OrderWaiting: change.waiting}
		}
		if len(change.removed) > 0 {
			details["order_id"], details["order_items"] = *was.OrderID, change.removed
		}
		record(line, BillHistoryEventItemQtyUpdated, details, ticket)
	}
	return events, changes, nil
}

// lockOrdersOfChangedLinesTx locks all orders that lose or change a line, and
// then the stock they took, before the first line is handled.
func lockOrdersOfChangedLinesTx(tx *gorm.DB, businessID uint, current []BillItem, after map[string]BillItem) error {
	var orderIDs []uint
	for _, was := range current {
		if line, kept := after[was.ID]; was.OrderID != nil && (!kept || !sameQuantityAndMoney(was, line)) {
			orderIDs = append(orderIDs, *was.OrderID)
		}
	}
	if len(orderIDs) < 2 {
		return nil // one line locks everything it needs in one go
	}
	orderIDs = uniqueSortedUintIDs(orderIDs)
	if err := tx.Model(&Order{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", orderIDs).Order("id").Pluck("id", &orderIDs).Error; err != nil {
		return fmt.Errorf("failed to lock orders of changed lines: %w", err)
	}
	return lockStockOfOrdersTx(tx, businessID, orderIDs...)
}

func bundleQuantityChanged(current []BillItem, after map[string]BillItem, dish BillItem) bool {
	return dish.BundleOccurrenceID != "" && slices.ContainsFunc(current, func(bundle BillItem) bool {
		return bundle.ItemType == billItemTypeBundle && bundle.BundleOccurrenceID == dish.BundleOccurrenceID &&
			after[bundle.ID].Quantity != bundle.Quantity
	})
}
