package fiscal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"
	"github.com/stdevmac/payverge/backend/internal/services/operational_alerts"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FailedJob is an invoice or credit note that could not be issued and will not
// be tried again by itself. No fiscal_receipts row exists for it, because the
// tax authority authorized nothing.
type FailedJob struct {
	ID            uint   `json:"id"`
	BillID        uint   `json:"bill_id"`
	BillNumber    string `json:"bill_number"`
	DisplayNumber *int64 `json:"display_number,omitempty"`
	TableLabel    string `json:"table_label,omitempty"`
	Action        string `json:"action"`
	// Amount is dollars (float64), as for IssuableBill.
	Amount       float64 `json:"amount"`
	ErrorCode    string  `json:"error_code"`
	ErrorMessage string  `json:"error_message"`
	// Voucher is the number last sent to the tax authority without a final
	// answer. A retry looks it up before anything else.
	Voucher   string    `json:"voucher,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	FailedAt  time.Time `json:"failed_at"`
}

// These events record who put a failed job back in the queue, or settled it by hand.
const (
	eventFailedJobRetried  = "failed_job_retried"
	eventFailedJobResolved = "failed_job_resolved"
)

// listsFailedJobs reports whether the filters ask for documents that failed for
// good. A job has no receipt type yet.
func (p ListReceiptsParams) listsFailedJobs() bool {
	if strings.TrimSpace(p.ReceiptType) != "" {
		return false
	}
	if p.NeedsAttention {
		return true
	}
	for _, status := range splitStatusFilter(p.Status) {
		if status == string(database.FiscalStatusFailedPermanent) {
			return true
		}
	}
	return false
}

// listFailedJobs returns the page's failed jobs and how many there are.
func (r *Repository) listFailedJobs(params ListReceiptsParams, limit, offset int) ([]FailedJob, int64, error) {
	query := r.openFailedJobs(params.BusinessID)
	if params.Start != nil {
		query = query.Where("j.created_at >= ?", params.Start.UTC())
	}
	if params.End != nil {
		query = query.Where("j.created_at < ?", params.End.UTC())
	}
	if q := strings.TrimSpace(params.Q); q != "" {
		pattern := "%" + strings.ToLower(q) + "%"
		query = query.Where(`EXISTS (
				SELECT 1 FROM bills b
				LEFT JOIN tables t ON t.id = b.table_id AND t.business_id = b.business_id
				WHERE b.id = j.bill_id AND (
					CAST(b.display_number AS TEXT) LIKE ?
					OR LOWER(COALESCE(b.bill_number, '')) LIKE ?
					OR LOWER(COALESCE(t.name, '')) LIKE ?
					OR LOWER(COALESCE(b.fiscal_customer_name, '')) LIKE ?))`,
			pattern, pattern, pattern, pattern)
	}
	query = query.Session(&gorm.Session{})

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total <= int64(offset) {
		return nil, total, nil
	}
	var rows []struct {
		FailedJob
		AmountCents int64
	}
	err := query.
		Select(`j.id, j.bill_id, COALESCE(bills.bill_number, '') AS bill_number, bills.display_number,
			COALESCE(tables.name, '') AS table_label, j.action,
			COALESCE(j.credit_amount_cents, original.total_amount_cents, bills.total_amount, 0) AS amount_cents,
			COALESCE(j.last_error_code, '') AS error_code,
			COALESCE(j.last_error_message, '') AS error_message,
			COALESCE(j.attempted_provider_receipt_id, '') AS voucher,
			j.created_at, j.updated_at AS failed_at`).
		Joins("LEFT JOIN bills ON bills.id = j.bill_id").
		Joins("LEFT JOIN tables ON tables.id = bills.table_id AND tables.business_id = bills.business_id").
		Joins("LEFT JOIN fiscal_receipts original ON original.id = j.receipt_id").
		Order("j.created_at DESC, j.id DESC").
		Limit(limit).Offset(offset).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	out := make([]FailedJob, len(rows))
	for i, row := range rows {
		out[i] = row.FailedJob
		out[i].Amount = float64(row.AmountCents) / 100.0
	}
	return out, total, nil
}

// openFailedJobs selects the failed jobs, as j, that need attention. A failed job
// is left out once its document exists after all: the bill got an invoice, or
// the invoice was credited in full. It is also left out when the bill was refunded
// in full and no document of it can exist: nothing is to be invoiced or credited.
func (r *Repository) openFailedJobs(businessID uint) *gorm.DB {
	return r.db.Table("fiscal_jobs j").
		Where("j.business_id = ? AND j.status = ? AND j.produced_receipt_id IS NULL",
			businessID, database.FiscalStatusFailedPermanent).
		Where(`((j.action = ? AND NOT EXISTS (
				SELECT 1 FROM fiscal_receipts r
				WHERE r.bill_id = j.bill_id AND r.action = ? AND r.status IN ?
				  AND r.id > COALESCE(j.reissue_of_receipt_id, 0) AND `+countedReceiptSQL("r")+`))
			OR (j.action = ? AND NOT EXISTS (
				SELECT 1 FROM fiscal_receipts r WHERE r.id = j.receipt_id AND r.status = ?)))`,
			ActionIssueReceipt, ActionIssueReceipt, InvoiceStatuses,
			ActionCreditNote, database.FiscalStatusCredited).
		Where(`NOT (j.receipt_id IS NULL AND j.attempted_provider_receipt_id IS NULL
			AND EXISTS (
				SELECT 1 FROM bills b WHERE b.id = j.bill_id AND (b.paid_amount <= 0 OR b.status = ?))
			AND (j.action = ? OR (
				NOT EXISTS (
					SELECT 1 FROM fiscal_receipts r
					WHERE r.bill_id = j.bill_id AND r.action = ? AND r.status = ? AND `+countedReceiptSQL("r")+`)
				AND NOT EXISTS (
					SELECT 1 FROM fiscal_jobs i
					WHERE i.bill_id = j.bill_id AND i.action = ?
					  AND (i.status IN ? OR (i.status = ? AND i.attempted_provider_receipt_id IS NOT NULL))))))`,
			database.BillStatusVoided, ActionIssueReceipt,
			ActionIssueReceipt, database.FiscalStatusAuthorized, ActionIssueReceipt,
			[]database.FiscalStatus{database.FiscalStatusPending, database.FiscalStatusFailedRetryable},
			database.FiscalStatusFailedPermanent)
}

// billJobState is what the unproductive jobs of a bill say about it.
type billJobState struct {
	busy         bool // a job is queued or being processed
	errorCode    string
	errorMessage string
}

// billJobStates reads the jobs of the listed bills that are queued, or whose
// invoice failed for good, in one query.
func (r *Repository) billJobStates(businessID uint, billIDs []uint) (map[uint]billJobState, error) {
	states := make(map[uint]billJobState, len(billIDs))
	if len(billIDs) == 0 {
		return states, nil
	}
	var jobs []database.FiscalJob
	if err := r.db.Select("id", "bill_id", "action", "status", "last_error_code", "last_error_message").
		Where("business_id = ? AND bill_id IN ? AND status IN ?", businessID, billIDs, []database.FiscalStatus{
			database.FiscalStatusPending, database.FiscalStatusFailedRetryable, database.FiscalStatusFailedPermanent,
		}).
		Order("id ASC").Find(&jobs).Error; err != nil {
		return nil, err
	}
	for _, job := range jobs {
		state := states[job.BillID]
		if job.Status != database.FiscalStatusFailedPermanent {
			state.busy = true
		} else if job.Action == ActionIssueReceipt {
			state.errorCode = strValue(job.LastErrorCode)
			state.errorMessage = strValue(job.LastErrorMessage)
		}
		states[job.BillID] = state
	}
	return states, nil
}

// inTx returns the service on tx.
func (s *Service) inTx(tx *gorm.DB) *Service {
	scoped := *s
	scoped.db = tx
	scoped.repo = NewRepository(tx)
	return &scoped
}

// forUpdate locks the selected rows where the database supports it.
func forUpdate(tx *gorm.DB) *gorm.DB {
	if rowLockingSupported(tx.Name()) {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

// failedJob loads an invoice or credit note of the venue that failed for good.
func failedJob(tx *gorm.DB, businessID, jobID uint) (database.FiscalJob, error) {
	var job database.FiscalJob
	if err := tx.Where("id = ? AND business_id = ? AND action IN ?",
		jobID, businessID, []string{ActionIssueReceipt, ActionCreditNote}).
		First(&job).Error; err != nil {
		return job, err
	}
	if job.Status != database.FiscalStatusFailedPermanent || job.ProducedReceiptID != nil {
		return job, ErrReceiptNotRetryable
	}
	return job, nil
}

// ResolveFailedJob closes a failed invoice or credit note that the operator
// settled at the tax authority by hand, so that it needs no attention any more.
// It issues nothing. The job keeps the number it last sent: if the document is
// requested again later, that number is still looked up first.
func (s *Service) ResolveFailedJob(ctx context.Context, businessID, jobID uint, actor string) error {
	var billID uint
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		job, err := failedJob(forUpdate(tx), businessID, jobID)
		if err != nil {
			return err
		}
		billID = job.BillID
		if err := tx.Model(&database.FiscalJob{}).Where("id = ?", job.ID).
			Update("status", database.FiscalStatusCancelled).Error; err != nil {
			return err
		}
		return tx.Create(&database.FiscalAuditEvent{
			BusinessID: businessID,
			ReceiptID:  job.ReceiptID,
			JobID:      &job.ID,
			Actor:      defaultActor(actor),
			EventType:  eventFailedJobResolved,
			Message:    fmt.Sprintf("operator marked a failed %s job as resolved", job.Action),
			Metadata: map[string]interface{}{
				"error_code": strValue(job.LastErrorCode),
				"voucher":    attemptedProviderReceiptID(job),
			},
		}).Error
	})
	if err == nil {
		s.settleFailureAlert(ctx, businessID, billID, operational_alerts.Actor{Name: defaultActor(actor)}, eventFailedJobResolved)
	}
	return err
}

// settleFailureAlert closes the alert the worker raised for a failed document of
// the bill, unless another one still needs attention. Best effort: the document
// is settled either way.
func (s *Service) settleFailureAlert(ctx context.Context, businessID, billID uint, actor operational_alerts.Actor, reason string) {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	var open int64
	err := NewRepository(s.db.WithContext(ctx)).openFailedJobs(businessID).Where("j.bill_id = ?", billID).Count(&open).Error
	if err == nil && open == 0 {
		err = operational_alerts.NewService(s.db).ResolveFiscalIssueFailedAlert(ctx, businessID, billID, actor, reason)
	}
	if err != nil {
		logger.Logger.Warnf("fiscal: could not close the failed invoice alert of bill %d: %v", billID, err)
	}
}

// RetryFailedJob puts an invoice or credit note that failed for good back in the
// queue, once its cause is fixed. The number it last sent stays on the job, so
// the worker looks it up before it asks for another one. An invoice that was never
// sent needs a paid bill, as in IssueReceipt.
func (s *Service) RetryFailedJob(ctx context.Context, businessID, jobID uint, actor string) error {
	settings, err := s.repo.GetActiveSettings(businessID)
	if err != nil {
		return err
	}
	if settings == nil {
		return ErrFiscalNotConfigured
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		job, err := failedJob(tx, businessID, jobID)
		if err != nil {
			return err
		}
		// The bill or the invoice is locked before the job, in the same order as
		// IssueReceipt and IssueManualCreditNote.
		var amount int64
		if job.CreditAmountCents != nil {
			amount = *job.CreditAmountCents
		}
		var receipt database.FiscalReceipt
		creditsInvoice := job.Action == ActionCreditNote && job.ReceiptID != nil
		if creditsInvoice {
			if receipt, err = lockCreditableReceipt(tx, businessID, *job.ReceiptID, amount); err != nil {
				return err
			}
		}
		if job.Action == ActionIssueReceipt {
			var bill database.Bill
			if err := forUpdate(tx).Select("id", "status", "paid_amount").
				Where("id = ? AND business_id = ?", job.BillID, businessID).First(&bill).Error; err != nil {
				return err
			}
			sent := job
			dropTestAttempt(&sent, issuerOf(*settings))
			if attemptedProviderReceiptID(sent) == "" &&
				(bill.Status != database.BillStatusPaid || bill.PaidAmount <= 0) {
				return ErrBillNotPaid
			}
		}
		unlocked := job
		if job, err = failedJob(forUpdate(tx), businessID, jobID); err != nil {
			return err
		}
		if !job.UpdatedAt.Equal(unlocked.UpdatedAt) {
			return ErrReceiptNotRetryable // someone else retried it meanwhile
		}
		if creditsInvoice {
			if amount == 0 {
				amount = receipt.TotalAmountCents
			}
			// Another credit note may have been issued since.
			credited, err := s.repo.SumLiveCreditCents(tx, receipt, job.ID, "")
			if err != nil {
				return err
			}
			if credited+amount > receipt.TotalAmountCents {
				return ErrCreditNoteExceedsReceipt
			}
		}
		res := tx.Model(&database.FiscalJob{}).
			Where("id = ? AND status = ?", job.ID, job.Status).
			Updates(revivedJobColumns(job, actor))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrReceiptNotRetryable
		}
		return tx.Create(&database.FiscalAuditEvent{
			BusinessID: businessID,
			ReceiptID:  job.ReceiptID,
			JobID:      &job.ID,
			Actor:      defaultActor(actor),
			EventType:  eventFailedJobRetried,
			Message:    fmt.Sprintf("operator requeued a failed %s job", job.Action),
			Metadata:   map[string]interface{}{"error_code": strValue(job.LastErrorCode)},
		}).Error
	})
}
