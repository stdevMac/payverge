// Package paidreceipt owns the non-blocking receipt side effect for a bill's
// transition to paid. Payment handlers call HandleBillPaid instead of talking
// to the print queue directly; a settlement without a payment queues the receipt
// in its own transaction (QueueInSettlement).
package paidreceipt

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	operationalalerts "github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
	printsvc "github.com/stdevmac/payverge/backend/internal/services/print"
)

type State string

const (
	StateNotApplicable       State = "not_applicable"
	StateQueued              State = "queued"
	StatePendingPrinter      State = "pending_printer"
	StateManualPrintRequired State = "manual_print_required"
)

type Result struct {
	State              State
	Job                *database.PrintJob
	ManualRecoveryPath string
}

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// HandleBillPaid creates (or returns) the single final receipt job for a paid
// bill. Printer and queue failures are deliberately returned after recording
// an operator alert; callers must log them but must not roll back settlement.
func (s *Service) HandleBillPaid(ctx context.Context, bill *database.Bill, source string) (Result, error) {
	result := Result{State: StateNotApplicable}
	if bill == nil || bill.Status != database.BillStatusPaid {
		return result, nil
	}
	result.ManualRecoveryPath = fmt.Sprintf(
		"/api/v1/inside/businesses/%d/print/jobs", bill.BusinessID,
	)
	if s == nil || s.db == nil {
		result.State = StateManualPrintRequired
		return result, fmt.Errorf("paid receipt queue unavailable")
	}

	started := time.Now()
	queue := printsvc.NewService(s.db)
	job, err := queue.Enqueue(ctx, printsvc.EnqueueParams{
		BusinessID: bill.BusinessID,
		Kind:       database.PrintJobKindReceipt,
		SourceType: "bill",
		SourceID:   bill.ID,
		Language:   printsvc.BusinessPrintLanguage(s.db, bill.BusinessID),
		CreatedBy:  "system",
	})
	result.Job = job
	if err != nil {
		result.State = StateManualPrintRequired
		s.logManualRecoveryAlert(ctx, bill, source, err)
		return result, err
	}
	if job.Status == database.PrintJobStatusPending && job.CreatedAt.Before(started) {
		// The settlement queued it (QueueInSettlement). Print it now instead of on
		// the next sweep of the retry worker, which takes over if this fails.
		if routed, err := queue.Reroute(ctx, job.ID, "system"); err == nil {
			job, result.Job = routed, routed
		}
	}

	switch job.Status {
	case database.PrintJobStatusPending:
		result.State = StatePendingPrinter
	case database.PrintJobStatusFailedRetryable, database.PrintJobStatusFailedPermanent:
		result.State = StateManualPrintRequired
		printErr := fmt.Errorf("receipt print job entered %s", job.Status)
		s.logManualRecoveryAlert(ctx, bill, source, printErr)
		return result, printErr
	default:
		result.State = StateQueued
	}
	return result, nil
}

// QueueInSettlement queues the receipt of a bill that became paid without a
// payment, inside the transaction that settles it. A failure never undoes the
// settlement: it is rolled back to a savepoint and staff are told to print the
// receipt themselves.
func QueueInSettlement(tx *gorm.DB, bill *database.Bill) {
	if bill == nil || bill.PaidAmount <= 0 || bill.TotalAmount <= 0 {
		return // nothing was sold
	}
	ctx := context.Background()
	err := tx.Transaction(func(sp *gorm.DB) error {
		return printsvc.NewService(sp).QueueReceiptTx(ctx, sp, bill.BusinessID, bill.ID)
	})
	if err == nil {
		return
	}
	log.Printf("queue receipt of bill %d settled without a payment failed: %v", bill.ID, err)
	if alertErr := tx.Transaction(func(sp *gorm.DB) error {
		return NewService(sp).raiseManualRecoveryAlert(ctx, bill, "settled_without_payment", err)
	}); alertErr != nil {
		log.Printf("raise paid-receipt manual recovery alert for bill %d failed: %v", bill.ID, alertErr)
	}
}

func (s *Service) logManualRecoveryAlert(ctx context.Context, bill *database.Bill, source string, enqueueErr error) {
	if err := s.raiseManualRecoveryAlert(ctx, bill, source, enqueueErr); err != nil {
		log.Printf("raise paid-receipt manual recovery alert for bill %d failed: %v", bill.ID, err)
	}
}

func (s *Service) raiseManualRecoveryAlert(ctx context.Context, bill *database.Bill, source string, enqueueErr error) error {
	source = strings.TrimSpace(source)
	if source == "" {
		source = "paid_transition"
	}
	_, err := operationalalerts.NewService(s.db).UpsertAlert(ctx, operationalalerts.UpsertAlertInput{
		BusinessID:   bill.BusinessID,
		AlertType:    database.OperationalAlertTypePrintQueueStale,
		ResourceType: database.OperationalAlertResourceTypeBill,
		ResourceID:   bill.ID,
		Priority:     database.OperationalAlertPriorityHigh,
		Title:        "Paid receipt needs manual printing",
		Body: fmt.Sprintf(
			"Bill %s is paid, but its final receipt was not queued. Print it manually from the bill.",
			bill.Label(),
		),
		Metadata: map[string]any{
			"settlement_source": source,
			"manual_recovery":   fmt.Sprintf("/api/v1/inside/businesses/%d/print/jobs", bill.BusinessID),
			"queue_error":       enqueueErr.Error(),
			"bill_id":           bill.ID,
			"bill_number":       bill.BillNumber,
			"display_number":    bill.DisplayNumber,
		},
	})
	return err
}
