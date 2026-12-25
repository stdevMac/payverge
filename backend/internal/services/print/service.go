package print

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// kitchenTicketKinds are the print kinds that must exist at most once per order.
// Two independent producers (approve-time enqueue and the orphan sweep) race to
// create these, so their check-then-insert is serialized on the order row.
var kitchenTicketKinds = []database.PrintJobKind{
	database.PrintJobKindKitchen,
	database.PrintJobKindBar,
}

func isKitchenTicketKind(k database.PrintJobKind) bool {
	for _, kk := range kitchenTicketKinds {
		if k == kk {
			return true
		}
	}
	return false
}

// orderChangeKinds are the tickets that correct one the kitchen already has.
// They exist at most once per bill event.
var orderChangeKinds = []database.PrintJobKind{
	database.PrintJobKindVoid,
	database.PrintJobKindModify,
}

func isOrderChangeKind(k database.PrintJobKind) bool {
	return k == database.PrintJobKindVoid || k == database.PrintJobKindModify
}

// isKitchenSideKind reports whether the kitchen or bar waits for this ticket.
func isKitchenSideKind(k database.PrintJobKind) bool {
	return isKitchenTicketKind(k) || isOrderChangeKind(k)
}

// ErrKindNotReprintable is returned by Reprint when the job's kind does not
// support reprinting (e.g. kitchen tickets).
var ErrKindNotReprintable = errors.New("kind not reprintable")

// ErrJobNotReprintableState prevents a manual copy while the original job can
// still print or retry. Creating another job in those states can put two
// physical receipts in front of the guest.
var ErrJobNotReprintableState = errors.New("job is not in a reprintable terminal state")

// ErrJobNotReroutable is returned when an operator asks to assign a printer to
// a job that already has one, or that is past the pending/unassigned window.
var ErrJobNotReroutable = errors.New("job is not waiting for a printer")

// ErrOrderCancelled is returned instead of queueing a kitchen ticket for an
// order that was cancelled before its ticket existed.
var ErrOrderCancelled = errors.New("order is cancelled")

// waitingForPrinter are the states a job without a printer can be routed from.
// Routing checks them in its UPDATE because a cancel can land while the ticket
// is rendered, and a cancelled ticket must not come back to life. The check on
// printer_id beside it lets only one of two concurrent routings win.
var waitingForPrinter = []database.PrintJobStatus{
	database.PrintJobStatusPending,
	database.PrintJobStatusFailedRetryable,
}

// staffReroutable also has the jobs the retry worker gave up on: printing one
// of those late is for staff to decide.
var staffReroutable = append([]database.PrintJobStatus{database.PrintJobStatusFailedPermanent}, waitingForPrinter...)

// ErrReceiptRequiresPaidBill prevents an operator or internal caller from
// producing a receipt (a representation of collected money) for an open or
// partially paid bill.
var ErrReceiptRequiresPaidBill = errors.New("receipt requires a paid bill")

// Service composes the Queue and Router to provide the high-level print
// operations used by HTTP handlers and background jobs.
type Service struct {
	db     *gorm.DB
	queue  *Queue
	router *Router
}

// NewService creates a Service backed by db.
func NewService(db *gorm.DB) *Service {
	return &Service{
		db:     db,
		queue:  NewQueue(db),
		router: NewRouter(db),
	}
}

// Enqueue validates params, inserts a pending PrintJob, and attempts to route
// it to an enabled printer. If a printer is found, the HTML payload is rendered
// and stored; the returned job has status=routed. Once the row exists the job
// will be printed or reported by RetryWorker, so a failure to route it is not
// an error: the job is returned unrouted. An error means nothing was queued.
func (s *Service) Enqueue(ctx context.Context, p EnqueueParams) (*database.PrintJob, error) {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	return s.EnqueueWithTx(ctx, s.db, p)
}

// QueueReceiptTx stores the final receipt of a paid bill without looking for a
// printer, which RetryWorker does within seconds of the commit. It runs entirely
// on tx, so a settlement that rolls back leaves no receipt behind.
func (s *Service) QueueReceiptTx(ctx context.Context, tx *gorm.DB, businessID, billID uint) error {
	now := time.Now()
	_, err := s.insertReceiptDeduped(ctx, tx, &database.PrintJob{
		BusinessID: businessID, Kind: database.PrintJobKindReceipt, SourceType: "bill", SourceID: billID,
		Status: database.PrintJobStatusPending, Language: normalizeJobLanguage(BusinessPrintLanguage(tx, businessID)),
		CreatedBy: defaultActor("system"), MaxAttempts: 6, NextAttemptAt: &now,
	})
	return err
}

// EnqueueWithTx is the transactional variant: callers (notably order create
// in IMP-04) pass a *gorm.DB tied to an open transaction so the print_jobs
// row commits atomically with the order row. The render/route step still
// runs through the parent DB (read-only) so missing printers don't tank
// the order create.
func (s *Service) EnqueueWithTx(ctx context.Context, tx *gorm.DB, p EnqueueParams) (*database.PrintJob, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if tx == nil {
		tx = s.db
	}

	job := &database.PrintJob{
		BusinessID: p.BusinessID,
		LocationID: p.LocationID,
		OrderID:    p.OrderID,
		Kind:       p.Kind,
		SourceType: p.SourceType,
		SourceID:   p.SourceID,
		Status:     database.PrintJobStatusPending,
		Language:   normalizeJobLanguage(p.Language),
		CreatedBy:  defaultActor(p.CreatedBy),
	}
	// Default maxAttempts via tag, but be explicit so SQLite tests don't
	// inherit the column default (which sometimes lags on auto-migrate).
	if job.MaxAttempts == 0 {
		job.MaxAttempts = 6
	}
	now := time.Now()
	job.NextAttemptAt = &now

	// Kitchen/bar tickets must exist at most once per order. The approve-time
	// enqueue and the orphan sweep both do check(OrderHasKitchenJob)-then-insert
	// with no DB backstop, so a narrow TOCTOU window (approve firing while the
	// 60s sweep tick runs its NOT EXISTS query) yields two tickets for one order.
	// Serialize the check+insert on the order row: lock it, re-check inside the
	// same tx, and no-op back the existing job if a peer producer won the race.
	if p.OrderID != nil && isKitchenTicketKind(p.Kind) {
		existing, err := s.insertKitchenTicketDeduped(ctx, tx, job, *p.OrderID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return existing, nil
		}
	} else if isOrderChangeKind(p.Kind) {
		// Validate guarantees the order id.
		existing, err := s.insertOrderChangeDeduped(ctx, tx, job, *p.OrderID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return existing, nil
		}
	} else if p.Kind == database.PrintJobKindReceipt && p.SourceType == "bill" && p.SourceID != 0 {
		// Receipt auto-fire can land from multiple settlement paths (plugin,
		// cash/alt, crypto). Dedup so a dual producer does not
		// double-print the same bill. Reprint intentionally creates a new job
		// with a different SourceType/flow and still uses plain Create.
		existing, err := s.insertReceiptDeduped(ctx, tx, job)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return existing, nil
		}
	} else if p.Kind == database.PrintJobKindReceipt && (p.SourceType == "reprint" || p.SourceType == database.PrintSourceFiscalReceipt) && p.SourceID != 0 {
		// The ticket with the invoice is another document than the receipt queued
		// at payment, whose HTML may date from before the authorization. The
		// fiscal delivery worker makes sure that it is queued once.
		if err := requirePaidReceiptBill(ctx, tx, p.BusinessID, p.SourceID, false); err != nil {
			return nil, err
		}
		if err := tx.WithContext(ctx).Create(job).Error; err != nil {
			return nil, err
		}
	} else if err := tx.WithContext(ctx).Create(job).Error; err != nil {
		return nil, err
	}

	printer, err := s.router.routeForKind(p.BusinessID, p.LocationID, p.Kind)
	if err != nil {
		if errors.Is(err, ErrNoPrinterForRole) {
			// No printer registered: leave the job pending for the retry
			// worker or for staff to assign one.
			return job, nil
		}
		log.Printf("[print] find printer for job %d failed, the retry worker takes over: %v", job.ID, err)
		return job, nil
	}

	html, err := s.renderHTML(ctx, p, *printer)
	if err != nil {
		// Don't leak the render error onto the open transaction — let the
		// retry worker reschedule the job after the parent commits. We log
		// the failure on the job row using a follow-up update.
		msg := err.Error()
		// Best-effort: record the render failure on the job row. We deliberately
		// do NOT return this error — that would roll back the parent transaction
		// (the bill/order being created) over a best-effort, async print render.
		// If the status write itself fails, log it for visibility; the job stays
		// Pending with NextAttemptAt set, so the retry worker still reschedules it.
		if uErr := tx.WithContext(ctx).Model(&database.PrintJob{}).Where("id = ? AND printer_id IS NULL AND status IN ?", job.ID, waitingForPrinter).
			Updates(map[string]interface{}{
				"status":     database.PrintJobStatusFailedRetryable,
				"last_error": msg,
			}).Error; uErr != nil {
			log.Printf("[print] mark job %d failed-retryable failed: %v", job.ID, uErr)
		}
		return job, nil
	}

	routedAt := time.Now()
	updates := map[string]interface{}{
		"printer_id":   printer.ID,
		"payload_html": html,
		"status":       database.PrintJobStatusRouted,
		"updated_at":   routedAt,
	}
	routed := tx.WithContext(ctx).Model(&database.PrintJob{}).
		Where("id = ? AND printer_id IS NULL AND status IN ?", job.ID, waitingForPrinter).Updates(updates)
	if routed.Error != nil {
		log.Printf("[print] route job %d failed, the retry worker takes over: %v", job.ID, routed.Error)
		return job, nil
	}
	if routed.RowsAffected == 0 {
		// Cancelled, or routed by the retry worker, in the meantime.
		var current database.PrintJob
		if err := tx.WithContext(ctx).First(&current, job.ID).Error; err != nil {
			log.Printf("[print] reload job %d failed: %v", job.ID, err)
			return job, nil
		}
		return &current, nil
	}
	job.PrinterID, job.PayloadHTML = &printer.ID, &html
	job.Status, job.UpdatedAt = database.PrintJobStatusRouted, routedAt
	// Wake events are best-effort hints. EnqueueWithTx may run inside an outer
	// transaction, so the durable print_jobs row and the recovery poll remain
	// authoritative if a browser claims before the outer commit is visible.
	publishPrintWake(job)
	return job, nil
}

// insertKitchenTicketDeduped inserts job atomically-once per order. It locks the
// order row (Postgres FOR UPDATE; a no-op but harmless on SQLite, where the
// single writer already serializes) so the approve-time producer and the orphan
// sweep cannot both pass the existence check and insert. If a kitchen/bar job
// for the order already exists, it returns that row and does NOT insert (nil
// error, non-nil existing). Otherwise it creates job and returns (nil, nil), or
// ErrOrderCancelled when the order was cancelled in the meantime.
//
// The whole check+insert runs in one transaction. Callers pass either s.db or an
// already-open tx; tx.Transaction nests via savepoint so both are safe.
func (s *Service) insertKitchenTicketDeduped(ctx context.Context, tx *gorm.DB, job *database.PrintJob, orderID uint) (*database.PrintJob, error) {
	return insertOncePerOrder(ctx, tx, job, orderID, "order_id = ? AND kind IN ?", orderID, kitchenTicketKinds)
}

// insertOrderChangeDeduped inserts a void or modify ticket unless its bill
// event already has one, in which case that job is returned.
func (s *Service) insertOrderChangeDeduped(ctx context.Context, tx *gorm.DB, job *database.PrintJob, orderID uint) (*database.PrintJob, error) {
	return insertOncePerOrder(ctx, tx, job, orderID,
		"business_id = ? AND source_type = ? AND source_id = ? AND kind IN ?",
		job.BusinessID, job.SourceType, job.SourceID, orderChangeKinds)
}

// insertOncePerOrder creates job unless a row already matches the condition,
// and returns that row if so. The check and the insert are serialized on the
// order row.
func insertOncePerOrder(ctx context.Context, tx *gorm.DB, job *database.PrintJob, orderID uint, condition string, args ...interface{}) (*database.PrintJob, error) {
	var existing *database.PrintJob
	err := tx.WithContext(ctx).Transaction(func(txn *gorm.DB) error {
		// Lock the order row so concurrent producers serialize on it. A missing
		// order (e.g. a bare source with no real order row) is not fatal — fall
		// through to the re-check, which then simply inserts.
		orderQuery := txn.Model(&database.Order{}).Select("id", "status").Where("id = ?", orderID)
		if isPostgres(txn) {
			orderQuery = orderQuery.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var order struct {
			ID     uint
			Status database.OrderStatus
		}
		if err := orderQuery.Take(&order).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var found database.PrintJob
		lookupErr := txn.Where(condition, args...).
			First(&found).Error
		if lookupErr == nil {
			existing = &found
			return nil
		}
		if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			return lookupErr
		}
		// Void tickets are for cancelled orders; kitchen tickets never are.
		if order.Status == database.OrderStatusOrderCancelled && isKitchenTicketKind(job.Kind) {
			return ErrOrderCancelled
		}
		return txn.Create(job).Error
	})
	if err != nil {
		return nil, err
	}
	return existing, nil
}

// insertReceiptDeduped inserts a receipt job at most once per paid cycle for
// (business_id, source_type=bill, source_id=bill.ID) among non-cancelled jobs.
// The paid-cycle boundary is bill.ClosedAt, then SettledAt, then CreatedAt for
// legacy rows; refund/reversal clears ClosedAt so repayment starts a new cycle
// and allows one new receipt. Concurrent settlement paths (plugin + fiscal
// delivery, cash confirm + webhook) both call Enqueue; without this they
// double-print. Returns the existing row when a peer won the race (nil error,
// non-nil existing); otherwise creates job and returns (nil, nil).
func (s *Service) insertReceiptDeduped(ctx context.Context, tx *gorm.DB, job *database.PrintJob) (*database.PrintJob, error) {
	var existing *database.PrintJob
	err := tx.WithContext(ctx).Transaction(func(txn *gorm.DB) error {
		// All automatic final receipts use source_type=bill/source_id=bill.ID.
		// Lock that durable parent before the existence check so independent
		// settlement callbacks cannot both observe an empty queue and insert.
		// SQLite already serializes its single writer; PostgreSQL needs the row
		// lock to close the READ COMMITTED check-then-insert race.
		cycleStart, err := paidReceiptCycleStart(ctx, txn, job.BusinessID, job.SourceID, true)
		if err != nil {
			return err
		}

		var found database.PrintJob
		lookupErr := txn.
			Where(
				"business_id = ? AND kind = ? AND source_type = ? AND source_id = ? AND status <> ?",
				job.BusinessID, database.PrintJobKindReceipt, job.SourceType, job.SourceID, database.PrintJobStatusCancelled,
			).
			Order("created_at DESC").
			Order("id DESC").
			First(&found).Error
		if lookupErr == nil {
			// Compare time.Time values in Go. SQLite stores timezone offsets as
			// text, whose lexical ordering can disagree with chronological order;
			// PostgreSQL returns the same absolute instant here.
			if !found.CreatedAt.Before(cycleStart) {
				existing = &found
				return nil
			}
			return txn.Create(job).Error
		}
		if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			return lookupErr
		}
		return txn.Create(job).Error
	})
	if err != nil {
		return nil, err
	}
	return existing, nil
}

func requirePaidReceiptBill(ctx context.Context, tx *gorm.DB, businessID, billID uint, lock bool) error {
	_, err := paidReceiptCycleStart(ctx, tx, businessID, billID, lock)
	return err
}

// paidReceiptCycleStart returns the durable boundary for the bill's current
// transition to paid. closed_at is cleared by refund/reversal and written again
// on repayment, so it distinguishes legitimate later receipt cycles while
// concurrent producers in the same cycle still serialize on the bill row.
func paidReceiptCycleStart(ctx context.Context, tx *gorm.DB, businessID, billID uint, lock bool) (time.Time, error) {
	var bill database.Bill
	query := tx.WithContext(ctx).
		Select("id", "status", "closed_at", "settled_at", "created_at", "updated_at").
		Where("id = ? AND business_id = ?", billID, businessID)
	if lock && isPostgres(tx) {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.First(&bill).Error; err != nil {
		return time.Time{}, err
	}
	// A closed bill with settled_at was settled too, see database.BillRemainingCents.
	// One closed unpaid has none and keeps its pre-bill.
	settled := bill.Status == database.BillStatusClosed && bill.SettledAt != nil
	if bill.Status != database.BillStatusPaid && !settled {
		return time.Time{}, ErrReceiptRequiresPaidBill
	}
	if bill.ClosedAt != nil && !bill.ClosedAt.IsZero() {
		return bill.ClosedAt.UTC(), nil
	}
	if bill.SettledAt != nil && !bill.SettledAt.IsZero() {
		return bill.SettledAt.UTC(), nil
	}
	// Compatibility for legacy paid rows without lifecycle timestamps. This
	// intentionally deduplicates their whole known history rather than risking
	// a duplicate physical receipt from an ambiguous cycle.
	if !bill.CreatedAt.IsZero() {
		return bill.CreatedAt.UTC(), nil
	}
	return time.Unix(0, 0).UTC(), nil
}

// MarkPrinted transitions a job to the Printed status and records PrintedAt.
// actor is informational and reserved for future audit-log use.
func (s *Service) MarkPrinted(ctx context.Context, id uint, actor string) error {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	// Only a job actually in flight (routed/printing) can be marked printed —
	// a browser double-fire or a late callback after cancel must not re-stamp a
	// terminal job's printed_at.
	if err := s.queue.TransitionGuarded(ctx, id, database.PrintJobStatusPrinted,
		[]database.PrintJobStatus{database.PrintJobStatusRouted, database.PrintJobStatusPrinting}, nil); err != nil {
		return err
	}
	// X-4: stamp the order's kitchen ack on successful kitchen/bar prints.
	if job, err := s.queue.Get(ctx, id); err == nil {
		recordKitchenAck(ctx, s.db, *job)
	}
	return nil
}

// Cancel transitions a job to the Cancelled status.
// actor is informational and reserved for future audit-log use.
func (s *Service) Cancel(ctx context.Context, id uint, actor string) error {
	// A job may only be cancelled while it is still non-terminal. Cancelling an
	// already-printed job (or one already failed_permanent/cancelled) must be
	// rejected rather than overwriting the terminal state.
	return s.queue.TransitionGuarded(ctx, id, database.PrintJobStatusCancelled,
		[]database.PrintJobStatus{
			database.PrintJobStatusPending,
			database.PrintJobStatusRouted,
			database.PrintJobStatusPrinting,
			database.PrintJobStatusFailedRetryable,
		}, nil)
}

// Reroute attempts to assign a printer to a job that never had one, after an
// operator has added or re-enabled a station. Used by the Recent Jobs recovery
// CTA, also for jobs the retry worker gave up on.
func (s *Service) Reroute(ctx context.Context, jobID uint, actor string) (*database.PrintJob, error) {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	job, err := s.queue.Get(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if job.PrinterID != nil || !slices.Contains(staffReroutable, job.Status) {
		return nil, ErrJobNotReroutable
	}
	refreshed, err := s.route(ctx, job, staffReroutable, actor)
	if err != nil {
		return nil, err
	}
	s.writePrintAudit(ctx, job.ID, defaultActor(actor), "reroute", map[string]interface{}{
		"printer_id": *refreshed.PrinterID,
	})
	return refreshed, nil
}

// route finds a printer for a stored job that has none, renders its ticket and
// wakes the station. It returns ErrJobNotReroutable when the job left the
// states in from, or got a printer, before the ticket was ready.
func (s *Service) route(ctx context.Context, job *database.PrintJob, from []database.PrintJobStatus, actor string) (*database.PrintJob, error) {
	if job.OrderID != nil && isKitchenTicketKind(job.Kind) {
		var cancelled int64
		if err := s.db.WithContext(ctx).Model(&database.Order{}).
			Where("id = ? AND status = ?", *job.OrderID, database.OrderStatusOrderCancelled).
			Count(&cancelled).Error; err != nil {
			return nil, err
		}
		if cancelled > 0 {
			return nil, ErrOrderCancelled
		}
	}

	printer, err := s.router.routeForKind(job.BusinessID, job.LocationID, job.Kind)
	if err != nil {
		if errors.Is(err, ErrNoPrinterForRole) {
			return nil, ErrNoPrinterForRole
		}
		return nil, err
	}

	params := EnqueueParams{
		BusinessID: job.BusinessID,
		LocationID: job.LocationID,
		OrderID:    job.OrderID,
		Kind:       job.Kind,
		SourceType: job.SourceType,
		SourceID:   job.SourceID,
		Language:   job.Language,
		CreatedBy:  defaultActor(actor),
	}
	html, err := s.renderHTML(ctx, params, *printer)
	if err != nil {
		msg := err.Error()
		_ = s.db.WithContext(ctx).Model(&database.PrintJob{}).Where("id = ? AND printer_id IS NULL AND status IN ?", job.ID, waitingForPrinter).
			Updates(map[string]interface{}{
				"status":     database.PrintJobStatusFailedRetryable,
				"last_error": msg,
			}).Error
		return nil, err
	}
	if err := s.queue.SetPrinterAndPayload(ctx, job.ID, printer.ID, html, from); err != nil {
		return nil, err
	}
	refreshed, err := s.queue.Get(ctx, job.ID)
	if err != nil {
		return nil, err
	}
	publishPrintWake(refreshed)
	return refreshed, nil
}

// Reprint creates a new print job from an existing one's parameters.
// Only bill and receipt kinds support reprinting; kitchen/bar/void/modify
// return ErrKindNotReprintable.
func (s *Service) Reprint(ctx context.Context, originalID uint, actor string) (*database.PrintJob, error) {
	original, err := s.queue.Get(ctx, originalID)
	if err != nil {
		return nil, err
	}
	if original.Kind != database.PrintJobKindBill && original.Kind != database.PrintJobKindReceipt {
		return nil, ErrKindNotReprintable
	}
	if !manualReprintState(original.Status) {
		return nil, ErrJobNotReprintableState
	}
	return s.Enqueue(ctx, EnqueueParams{
		BusinessID: original.BusinessID,
		LocationID: original.LocationID,
		Kind:       original.Kind,
		// Reprints are deliberate operator actions and must bypass the
		// source_type=bill auto-receipt dedupe path. SourceID still identifies
		// the bill used to render the payload.
		SourceType: "reprint",
		SourceID:   original.SourceID,
		Language:   original.Language,
		CreatedBy:  actor,
	})
}

func manualReprintState(status database.PrintJobStatus) bool {
	switch status {
	case database.PrintJobStatusPrinted,
		database.PrintJobStatusFailed,
		database.PrintJobStatusFailedPermanent,
		database.PrintJobStatusCancelled:
		return true
	default:
		return false
	}
}

// renderHTML produces the HTML payload for the given job params and printer.
func (s *Service) renderHTML(ctx context.Context, p EnqueueParams, printer database.Printer) (string, error) {
	switch p.Kind {
	case database.PrintJobKindBill:
		in, err := buildBillInputFromBill(ctx, s.db, p.SourceID, p.BusinessID, p.Language)
		if err != nil {
			return "", err
		}
		return formatters.Bill(in, printer.PaperWidthMM)

	case database.PrintJobKindReceipt:
		in, err := buildReceiptInputFromBill(ctx, s.db, p.SourceID, p.BusinessID, p.Language)
		if err != nil {
			return "", err
		}
		return formatters.Receipt(in, printer.PaperWidthMM)

	case database.PrintJobKindKitchen, database.PrintJobKindBar:
		// IMP-13: kitchen + bar tickets share the same modifier/allergen
		// payload. SourceID is the Order.ID per the orphan_sweep contract.
		orderID := p.SourceID
		if p.OrderID != nil && *p.OrderID != 0 {
			orderID = *p.OrderID
		}
		in, err := buildKitchenTicketInputFromOrder(ctx, s.db, orderID, p.BusinessID, p.Language)
		if err != nil {
			return "", err
		}
		return formatters.KitchenTicket(in, printer.PaperWidthMM)

	case database.PrintJobKindVoid, database.PrintJobKindModify:
		in, err := buildOrderChangeInput(ctx, s.db, p)
		if err != nil {
			return "", err
		}
		if p.Kind == database.PrintJobKindVoid {
			return formatters.VoidTicket(in, printer.PaperWidthMM)
		}
		return formatters.ModifyTicket(in, printer.PaperWidthMM)

	default:
		return "", fmt.Errorf("unknown print job kind %q", p.Kind)
	}
}

// browserPaperWidthMM is the ticket width for a print without a printer.
const browserPaperWidthMM = 80

// PrintBill prints a bill because someone asked for it. A paid bill gives its
// receipt when the caller may print receipts, as one more copy next to the
// automatic one. With a bill printer the ticket is queued and the job returned.
// Without one, the HTML is returned for the browser that asked to print, and
// nothing is stored: a waiting job would come out of a printer added later.
func (s *Service) PrintBill(ctx context.Context, p EnqueueParams, mayPrintReceipt bool) (*database.PrintJob, string, error) {
	if mayPrintReceipt {
		switch err := requirePaidReceiptBill(ctx, s.db, p.BusinessID, p.SourceID, false); {
		case err == nil:
			p.Kind, p.SourceType = database.PrintJobKindReceipt, "reprint"
		case !errors.Is(err, ErrReceiptRequiresPaidBill):
			return nil, "", err
		}
	}
	_, err := s.router.routeForKind(p.BusinessID, p.LocationID, p.Kind)
	if errors.Is(err, ErrNoPrinterForRole) {
		p.Language = normalizeJobLanguage(p.Language)
		html, err := s.renderHTML(ctx, p, database.Printer{PaperWidthMM: browserPaperWidthMM})
		return nil, html, err
	}
	// Enqueue looks for the printer again and leaves other failures to the
	// retry worker.
	job, err := s.Enqueue(ctx, p)
	return job, "", err
}

// normalizeJobLanguage collapses a requested job language onto the canonical
// label-bundle tier ("en" / "es" / "es-AR"). Explicit fallback chain:
// recognized Spanish family (es, es-AR in any tolerated spelling) → its
// bundle; everything else — empty string, the 18 other guest locales,
// unknown tags — → "en".
func normalizeJobLanguage(in string) string {
	return formatters.CanonicalPrintLanguage(in)
}

// defaultActor returns "system" when in is empty.
func defaultActor(in string) string {
	if in == "" {
		return "system"
	}
	return in
}

// roleForKind maps a PrintJobKind to the printer role string used by the Router.
func roleForKind(k database.PrintJobKind) string {
	switch k {
	case database.PrintJobKindBill, database.PrintJobKindReceipt:
		return "bill"
	case database.PrintJobKindBar:
		return "bar"
	default:
		return "kitchen"
	}
}

// ---- Wave 4 browser-agent lease API (wrappers over Queue) ----

// DefaultBrowserLease is the default lease duration granted on claim/renew.
const DefaultBrowserLease = 45 * time.Second

// ClaimBrowserJob leases the next browser-transport job for the business to
// clientID. Returns (nil, nil) when the queue is empty.
func (s *Service) ClaimBrowserJob(ctx context.Context, businessID uint, clientID string, now time.Time, leaseDur time.Duration) (*database.PrintJob, error) {
	if leaseDur <= 0 {
		leaseDur = DefaultBrowserLease
	}
	return s.queue.ClaimBrowserJob(ctx, businessID, clientID, now, leaseDur)
}

// ClaimBrowserJobForPrinter leases work only for the browser station selected
// by the operator.
func (s *Service) ClaimBrowserJobForPrinter(ctx context.Context, businessID, printerID uint, clientID string, now time.Time, leaseDur time.Duration) (*database.PrintJob, error) {
	if leaseDur <= 0 {
		leaseDur = DefaultBrowserLease
	}
	return s.queue.ClaimBrowserJobForPrinter(ctx, businessID, printerID, clientID, now, leaseDur)
}

// ClaimAuthorizedBrowserJobForPrinter limits a station lease to job kinds the
// authenticated operator may actually print.
func (s *Service) ClaimAuthorizedBrowserJobForPrinter(ctx context.Context, businessID, printerID uint, allowedKinds []database.PrintJobKind, clientID string, now time.Time, leaseDur time.Duration) (*database.PrintJob, error) {
	if leaseDur <= 0 {
		leaseDur = DefaultBrowserLease
	}
	return s.queue.ClaimAuthorizedBrowserJobForPrinter(ctx, businessID, printerID, allowedKinds, clientID, now, leaseDur)
}

// RenewBrowserLease extends the lease held by clientID.
func (s *Service) RenewBrowserLease(ctx context.Context, jobID uint, clientID string, now time.Time, leaseDur time.Duration) error {
	if leaseDur <= 0 {
		leaseDur = DefaultBrowserLease
	}
	return s.queue.RenewBrowserLease(ctx, jobID, clientID, now, leaseDur)
}

// MarkPresented records dialog presentation without confirming the print.
// actor is recorded on the print audit log when available.
func (s *Service) MarkPresented(ctx context.Context, jobID uint, clientID string, now time.Time, actor string) error {
	if err := s.queue.MarkPresented(ctx, jobID, clientID, now); err != nil {
		return err
	}
	s.writePrintAudit(ctx, jobID, actor, "browser_presented", nil)
	return nil
}

// ConfirmPrinted is the explicit operator "Printed" confirmation.
func (s *Service) ConfirmPrinted(ctx context.Context, jobID uint, clientID string, now time.Time, actor string) error {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	if err := s.queue.ConfirmPrinted(ctx, jobID, clientID, now); err != nil {
		return err
	}
	if job, err := s.queue.Get(ctx, jobID); err == nil {
		recordKitchenAck(ctx, s.db, *job)
	}
	s.writePrintAudit(ctx, jobID, actor, "browser_confirmed", nil)
	return nil
}

// RetryBrowserJob returns the job to the routed queue for re-presentation.
func (s *Service) RetryBrowserJob(ctx context.Context, jobID uint, clientID string, now time.Time, actor string) error {
	if err := s.queue.RetryBrowserJob(ctx, jobID, clientID, now); err != nil {
		return err
	}
	s.writePrintAudit(ctx, jobID, actor, "browser_retry", nil)
	return nil
}

// FailBrowserJob permanently fails a leased browser job (Cancel from the
// confirmation panel).
func (s *Service) FailBrowserJob(ctx context.Context, jobID uint, clientID string, now time.Time, actor, reason string) error {
	if err := s.queue.FailBrowserJob(ctx, jobID, clientID, now, reason); err != nil {
		return err
	}
	s.writePrintAudit(ctx, jobID, actor, "browser_failed", map[string]interface{}{"reason": reason})
	return nil
}

// ReclaimExpiredBrowserLeases recovers jobs whose browser agent died mid-lease.
func (s *Service) ReclaimExpiredBrowserLeases(ctx context.Context, now time.Time) (int64, error) {
	return s.queue.ReclaimExpiredBrowserLeases(ctx, now)
}

// writePrintAudit best-effort records an operator-visible audit row. Failures
// are swallowed so audit never blocks the print state machine.
func (s *Service) writePrintAudit(ctx context.Context, jobID uint, actor, action string, meta map[string]interface{}) {
	if s.db == nil {
		return
	}
	job, err := s.queue.Get(ctx, jobID)
	if err != nil {
		return
	}
	if actor == "" {
		actor = "system"
	}
	entry := database.PrintAuditLog{
		BusinessID: job.BusinessID,
		Actor:      actor,
		Action:     action,
		PrintJobID: &jobID,
		PrinterID:  job.PrinterID,
	}
	if meta != nil {
		if raw, mErr := json.Marshal(meta); mErr == nil {
			entry.Metadata = database.JSONRawMessage(raw)
		}
	}
	_ = s.db.WithContext(ctx).Create(&entry).Error
}

// BusinessPrintLanguage resolves the print language for auto-enqueued jobs
// (auto-receipt on paid, kitchen tickets on approve, printer test pages): the
// print language chosen for the venue, else its guest language normalized onto
// the label-bundle tier, where Spanish in Argentina is es-AR. It is "en" when
// the business row is missing, both are empty, or db is unavailable.
func BusinessPrintLanguage(db *gorm.DB, businessID uint) string {
	if db == nil || businessID == 0 {
		return "en"
	}
	var business struct {
		PrintLanguage   *string
		DefaultLanguage string
		Country         string
	}
	if err := db.Model(&database.Business{}).
		Select("print_language", "default_language", "country").
		Where("id = ?", businessID).
		Take(&business).Error; err != nil {
		return "en"
	}
	if chosen, ok := formatters.ParsePrintLanguage(strDeref(business.PrintLanguage)); ok {
		return chosen
	}
	lang := formatters.CanonicalPrintLanguage(business.DefaultLanguage)
	if lang == "es" && isArgentina(business.Country) {
		return "es-AR"
	}
	return lang
}

// ChosenPrintLanguage is the print language someone picked for the venue, or
// fallback when nobody did.
func (s *Service) ChosenPrintLanguage(ctx context.Context, businessID uint, fallback string) string {
	var chosen []*string
	if err := s.db.WithContext(ctx).Model(&database.Business{}).
		Where("id = ?", businessID).
		Pluck("print_language", &chosen).Error; err != nil || len(chosen) == 0 {
		return fallback
	}
	if lang, ok := formatters.ParsePrintLanguage(strDeref(chosen[0])); ok {
		return lang
	}
	return fallback
}

// isArgentina also takes the country name, which older venues typed by hand.
func isArgentina(country string) bool {
	country = strings.TrimSpace(country)
	return strings.EqualFold(country, "AR") || strings.EqualFold(country, "Argentina")
}
