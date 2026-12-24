package print

import (
	"errors"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// SourceTypeBillEvent marks a job whose SourceID is a BillHistoryEvent.ID. Order
// change tickets use it: the event identifies the change and holds what the
// order no longer does.
const SourceTypeBillEvent = "bill_event"

// EnqueueParams is the input to print.Service.Enqueue.
type EnqueueParams struct {
	BusinessID uint
	LocationID *uint
	Kind       database.PrintJobKind
	SourceType string
	SourceID   uint
	Language   string
	CreatedBy  string
	// OrderID lets the IMP-04 self-healing sweep correlate kitchen tickets
	// back to their order. Required for void and modify tickets; nil for
	// non-order print jobs.
	OrderID *uint
}

// Validate returns nil when the params describe a queuable job.
func (p EnqueueParams) Validate() error {
	if p.BusinessID == 0 {
		return errors.New("business_id is required")
	}
	if !isRenderableKind(p.Kind) {
		return errors.New("invalid or unrenderable kind")
	}
	if p.SourceType == "" {
		return errors.New("source_type is required")
	}
	if p.SourceID == 0 {
		return errors.New("source_id is required")
	}
	if !sourceTypeMatchesKind(p.Kind, p.SourceType) {
		return errors.New("source_type does not match print job kind")
	}
	if isOrderChangeKind(p.Kind) && (p.OrderID == nil || *p.OrderID == 0) {
		return errors.New("order_id is required for void and modify tickets")
	}
	return nil
}

func sourceTypeMatchesKind(kind database.PrintJobKind, sourceType string) bool {
	switch kind {
	case database.PrintJobKindBill, database.PrintJobKindReceipt:
		// "reprint" is internal provenance for a deliberate copy. SourceID still
		// references the bill used by the formatter.
		return sourceType == "bill" || sourceType == "reprint" ||
			(kind == database.PrintJobKindReceipt && sourceType == database.PrintSourceFiscalReceipt)
	case database.PrintJobKindKitchen, database.PrintJobKindBar:
		return sourceType == "order"
	case database.PrintJobKindVoid, database.PrintJobKindModify:
		return sourceType == SourceTypeBillEvent
	default:
		return false
	}
}

// isRenderableKind is the allowlist of print kinds that renderHTML can actually
// produce. A job whose HTML cannot be rendered must never be queued: it would
// insert, route, fail render, and burn the full retry budget into a
// dead-letter. Add a kind here only when its formatter ships.
func isRenderableKind(k database.PrintJobKind) bool {
	switch k {
	case database.PrintJobKindBill, database.PrintJobKindReceipt,
		database.PrintJobKindKitchen, database.PrintJobKindBar,
		database.PrintJobKindVoid, database.PrintJobKindModify:
		return true
	}
	return false
}
