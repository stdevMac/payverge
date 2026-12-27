package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// OrderTicketChange describes a committed change the kitchen must hear about:
// an order was cancelled, or a voided bill line, or some units of one, were
// taken off its ticket.
type OrderTicketChange struct {
	BusinessID uint
	OrderID    uint
	// BillEventID is the BillHistoryEvent written with the change. It
	// identifies the change, so consumers can use it to act only once.
	BillEventID uint
	// OrderCancelled is true when nothing is left to prepare.
	OrderCancelled bool
	// OrderWaiting is true when only the quantity of an order that still waits
	// for approval changed. The kitchen has nothing to correct, so no ticket is
	// announced for it.
	OrderWaiting bool
	Actor        string
}

// orderTicketChangePublisher lets the print queue react to order changes. The
// print service imports this package, so the dependency can only point this
// way through a hook. Unset (as in database-only tests), changes are silent.
var orderTicketChangePublisher func(change OrderTicketChange)

// SetOrderTicketChangePublisher registers the callback invoked once for each
// committed OrderTicketChange. Call it during startup; nil removes it.
func SetOrderTicketChangePublisher(fn func(change OrderTicketChange)) {
	orderTicketChangePublisher = fn
}

// notifyOrderTicketChanged must only run after the change has committed: a
// ticket for a rolled back void would stop the kitchen from cooking a live
// order.
func notifyOrderTicketChanged(change OrderTicketChange) {
	if orderTicketChangePublisher != nil {
		orderTicketChangePublisher(change)
	}
}

const (
	billItemTypeBundle     = "bundle"
	billItemTypeBundleItem = "bundle_item"
	billItemTypeDiscount   = "discount"
)

// IsKitchenOrderItem reports whether an order line is something to prepare.
// Discounts and bundle headers are money lines; a bundle's dishes are their
// own lines.
func IsKitchenOrderItem(item OrderItem) bool {
	return item.Quantity > 0 && item.ItemType != billItemTypeDiscount && item.ItemType != billItemTypeBundle
}

// cancelUnprintedKitchenJobsTx cancels the kitchen and bar tickets of a
// cancelled order that no printer has started on, including those the print
// queue gave up on, which staff can still send. If the kitchen never got a
// ticket, a change ticket still in the queue is about nothing and goes too.
func cancelUnprintedKitchenJobsTx(tx *gorm.DB, orderID uint) error {
	cancel := func(where string, args ...interface{}) (int64, error) {
		res := tx.Model(&PrintJob{}).
			Where("order_id = ? AND (status IN ? OR (status = ? AND printer_id IS NULL))", orderID, []PrintJobStatus{
				PrintJobStatusPending, PrintJobStatusRouted, PrintJobStatusFailedRetryable,
			}, PrintJobStatusFailedPermanent).
			Where(where, args...).
			Updates(map[string]interface{}{"status": PrintJobStatusCancelled, "updated_at": time.Now()})
		if res.Error != nil {
			return 0, fmt.Errorf("failed to cancel unprinted kitchen tickets: %w", res.Error)
		}
		return res.RowsAffected, nil
	}
	cancelled, err := cancel("kind IN ?", []PrintJobKind{PrintJobKindKitchen, PrintJobKindBar})
	if err != nil || cancelled == 0 {
		return err
	}
	sent, err := KitchenMayHaveTicket(tx, orderID)
	if err != nil || sent {
		return err
	}
	_, err = cancel("kind = ?", PrintJobKindModify)
	return err
}

// KitchenMayHaveTicket reports whether a kitchen or bar ticket of the order
// printed, is printing or may still print. A cancelled job counts only if a
// printer had already started on it once.
func KitchenMayHaveTicket(db *gorm.DB, orderID uint) (bool, error) {
	var count int64
	err := db.Model(&PrintJob{}).
		Where("order_id = ? AND kind IN ?", orderID, []PrintJobKind{PrintJobKindKitchen, PrintJobKindBar}).
		Where("status <> ? OR attempt_count > 0", PrintJobStatusCancelled).
		Count(&count).Error
	return count > 0, err
}
