package fiscal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FailedJob is an invoice or credit note that could not be issued and will not
// be tried again by itself. No fiscal_receipts row exists for it, because the
// tax authority authorized nothing.
type FailedJob struct {
	ID         uint   `json:"id"`
	BillID     uint   `json:"bill_id"`
	BillNumber string `json:"bill_number"`
	TableLabel string `json:"table_label,omitempty"`
	Action     string `json:"action"`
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

// eventFailedJobRetried records who put a failed job back in the queue.
const eventFailedJobRetried = "failed_job_retried"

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

// listFailedJobs returns the page's failed jobs and how many there are. A failed
// job is left out once its document exists after all: the bill got an invoice, or
// the invoice was credited in full.
func (r *Repository) listFailedJobs(params ListReceiptsParams, limit, offset int) ([]FailedJob, int64, error) {
	query := r.db.Table("fiscal_jobs j").
		Where("j.business_id = ? AND j.status = ? AND j.produced_receipt_id IS NULL",
			params.BusinessID, database.FiscalStatusFailedPermanent).
		Where(`((j.action = ? AND NOT EXISTS (
				SELECT 1 FROM fiscal_receipts r
				WHERE r.bill_id = j.bill_id AND r.action = ? AND r.status IN ?
				  AND r.id > COALESCE(j.reissue_of_receipt_id, 0)))
			OR (j.action = ? AND NOT EXISTS (
				SELECT 1 FROM fiscal_receipts r WHERE r.id = j.receipt_id AND r.status = ?)))`,
			ActionIssueReceipt, ActionIssueReceipt, InvoiceStatuses,
			ActionCreditNote, database.FiscalStatusCredited)
	if params.Start != nil {
		query = query.Where("j.created_at >= ?", params.Start.UTC())
	}
	if params.End != nil {
		query = query.Where("j.created_at < ?", params.End.UTC())
	}
	if q := strings.TrimSpace(params.Q); q != "" {
		pattern := "%" + strings.ToLower(q) + "%"
		query = query.Where(`(CAST(j.bill_id AS TEXT) LIKE ? OR EXISTS (
				SELECT 1 FROM bills b
				LEFT JOIN tables t ON t.id = b.table_id AND t.business_id = b.business_id
				WHERE b.id = j.bill_id AND (
					LOWER(COALESCE(b.bill_number, '')) LIKE ?
					OR LOWER(COALESCE(t.name, '')) LIKE ?
					OR LOWER(COALESCE(b.fiscal_customer_name, '')) LIKE ?)))`,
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
		Select(`j.id, j.bill_id, COALESCE(bills.bill_number, '') AS bill_number,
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
	if rowLockingSupported(tx.Dialector.Name()) {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

// RetryFailedJob puts an invoice or credit note that failed for good back in the
// queue, once its cause is fixed. The number it last sent stays on the job, so
// the worker looks it up before it asks for another one.
func (s *Service) RetryFailedJob(ctx context.Context, businessID, jobID uint, actor string) error {
	settings, err := s.repo.GetActiveSettings(businessID)
	if err != nil {
		return err
	}
	if settings == nil {
		return ErrFiscalNotConfigured
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var job database.FiscalJob
		if err := forUpdate(tx).Where("id = ? AND business_id = ? AND action IN ?",
			jobID, businessID, []string{ActionIssueReceipt, ActionCreditNote}).
			First(&job).Error; err != nil {
			return err
		}
		if job.Status != database.FiscalStatusFailedPermanent || job.ProducedReceiptID != nil {
			return ErrReceiptNotRetryable
		}
		if job.Action == ActionCreditNote && job.ReceiptID != nil {
			var amount int64
			if job.CreditAmountCents != nil {
				amount = *job.CreditAmountCents
			}
			receipt, err := lockCreditableReceipt(tx, businessID, *job.ReceiptID, amount)
			if err != nil {
				return err
			}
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
