package database

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrReductionNeedsManager is returned when the caller may not take a dish off
// this bill. Handlers answer 403 with the code manager_required.
var ErrReductionNeedsManager = errors.New("a manager must remove this dish")

// BillReductionLimit says which dishes the person behind a request may take off
// a bill, by voiding or lowering a line or by cancelling its order. It is
// checked inside the transaction that holds the bill's lock, so a payment or an
// approval that lands first counts.
type BillReductionLimit int

const (
	// ReductionUnlimited is for owners, managers, staff with bills:refund, and
	// changes that no staff member asked for (guests, sweeps).
	ReductionUnlimited BillReductionLimit = iota
	// ReductionBeforeKitchen allows a dish only while its order waits for
	// approval and nothing is paid on the bill.
	ReductionBeforeKitchen
	// ReductionByKitchen is ReductionBeforeKitchen for cooks, who take no
	// payments: they may also refuse an accepted order on an unpaid bill.
	ReductionByKitchen
)

func firstReductionLimit(limits []BillReductionLimit) BillReductionLimit {
	if len(limits) == 0 {
		return ReductionUnlimited
	}
	return limits[0]
}

// checkLineTx decides about one bill line. The caller holds the bill's lock. A
// line without an order never waited for the kitchen, so nothing shows that it
// was not served.
func (limit BillReductionLimit) checkLineTx(tx *gorm.DB, bill *Bill, item BillItem) error {
	if limit == ReductionUnlimited {
		return nil
	}
	if bill.PaidAmount > 0 || item.OrderID == nil {
		return ErrReductionNeedsManager
	}
	var order Order
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "bill_id", "status").First(&order, *item.OrderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrReductionNeedsManager
	}
	if err != nil {
		return fmt.Errorf("failed to lock order of bill line: %w", err)
	}
	if order.BillID != bill.ID || order.Status != OrderStatusPending {
		return ErrReductionNeedsManager
	}
	return nil
}

// CheckLinesReplaced decides about a whole new list of lines: every line that
// is gone, lower or no longer tied to its order must be one the caller may take
// off, and no new line may lower the total.
func (limit BillReductionLimit) CheckLinesReplaced(tx *gorm.DB, bill *Bill, current, next []BillItem) error {
	if limit == ReductionUnlimited {
		return nil
	}
	nextByID := make(map[string]BillItem, len(next))
	for _, item := range next {
		if _, duplicate := nextByID[item.ID]; duplicate && item.ID != "" {
			return ErrReductionNeedsManager
		}
		nextByID[item.ID] = item
	}
	known := make(map[string]bool, len(current))
	for _, before := range current {
		known[before.ID] = true
		after, kept := nextByID[before.ID]
		// A waiting line may go down to nothing, not below: that would pay for
		// other dishes. A discount may not grow either.
		if kept && normalizeMoneyCents(after.Subtotal) < min(normalizeMoneyCents(before.Subtotal), 0) {
			return ErrReductionNeedsManager
		}
		if kept && after.Quantity >= before.Quantity &&
			normalizeMoneyCents(after.Subtotal) >= normalizeMoneyCents(before.Subtotal) &&
			sameOrderID(before.OrderID, after.OrderID) {
			continue
		}
		if err := limit.checkLineTx(tx, bill, before); err != nil {
			return err
		}
	}
	for _, item := range next {
		if !known[item.ID] && (item.Subtotal < 0 || item.OrderID != nil || item.ItemType == billItemTypeDiscount) {
			return ErrReductionNeedsManager
		}
	}
	return nil
}

// checkDiscountsCovered refuses a change that leaves a discount larger than the
// dishes it was given on. A discount that no offer explains keeps its amount, so
// without its dishes it would pay for others.
func (limit BillReductionLimit) checkDiscountsCovered(before, after []BillItem) error {
	if limit == ReductionUnlimited {
		return nil
	}
	sums := func(items []BillItem) map[billDiscountCohort]int64 {
		out := map[billDiscountCohort]int64{}
		for i := range items {
			out[billDiscountCohortOf(&items[i])] += normalizeMoneyCents(items[i].Subtotal)
		}
		return out
	}
	was := sums(before)
	for cohort, cents := range sums(after) {
		if cents < 0 && cents < was[cohort] {
			return ErrReductionNeedsManager
		}
	}
	return nil
}

func sameOrderID(a, b *uint) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// CheckOrderCancelTx decides about cancelling a whole order. The caller holds
// the locks of the bill and the order.
func (limit BillReductionLimit) CheckOrderCancelTx(tx *gorm.DB, order *Order) error {
	if limit == ReductionUnlimited {
		return nil
	}
	if order.Status != OrderStatusPending && limit != ReductionByKitchen {
		return ErrReductionNeedsManager
	}
	if order.BillID == 0 {
		return nil
	}
	var bill Bill
	if err := tx.Select("id", "paid_amount", "items").First(&bill, order.BillID).Error; err != nil {
		return fmt.Errorf("failed to load bill for order cancel: %w", err)
	}
	if bill.PaidAmount == 0 {
		return nil
	}
	if order.Status == OrderStatusPending {
		// A waiting order that the bill does not charge yet takes nothing off.
		lines, err := billItemsForBillSnapshotConn(tx, bill.ID, bill.Items)
		if err != nil {
			return fmt.Errorf("failed to read bill lines for order cancel: %w", err)
		}
		charged := false
		for _, line := range lines {
			// A line without an order can be from 1.0.3 and belong to this one.
			charged = charged || line.OrderID == nil || *line.OrderID == order.ID
		}
		if !charged {
			return nil
		}
	}
	return ErrReductionNeedsManager
}
