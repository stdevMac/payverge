package fiscal

import (
	"context"
	"fmt"

	"github.com/stdevmac/payverge/backend/internal/database"

	"gorm.io/gorm"
)

const environmentSandbox = "sandbox"

// countedReceiptSQL is true for the rows of the fiscal_receipts alias that count
// as a document of their bill. Once the venue issues in production, an invoice
// known to be from the tax authority's test system does not: it is no legal
// document. One of unknown environment does, because it may be real.
func countedReceiptSQL(alias string) string {
	return fmt.Sprintf(`NOT (COALESCE(%[1]s.environment, '') = '%[2]s' AND EXISTS (
		SELECT 1 FROM business_fiscal_settings active
		WHERE active.business_id = %[1]s.business_id AND active.environment = '%[3]s'))`,
		alias, environmentSandbox, environmentProduction)
}

// CountedReceipts leaves out the test invoices of a venue that issues in
// production.
func CountedReceipts(tx *gorm.DB) *gorm.DB {
	return tx.Where(countedReceiptSQL("fiscal_receipts"))
}

// issueJobOfBill returns the job that already issues the invoice input asks for,
// or nil. A production invoice is not held up by a job of the test system. A job
// of unknown environment holds up both, and in the test system any job does, as
// the bill may have a real invoice.
func issueJobOfBill(tx *gorm.DB, input CreateJobInput) (*database.FiscalJob, error) {
	reissueOf := uint(0)
	if input.ReissueOfReceiptID != nil {
		reissueOf = *input.ReissueOfReceiptID
	}
	query := tx.Where("bill_id = ? AND action = ? AND COALESCE(reissue_of_receipt_id, 0) = ?",
		input.BillID, ActionIssueReceipt, reissueOf)
	if input.Environment == environmentProduction {
		query = query.Where("COALESCE(environment, '') <> ?", environmentSandbox)
	}
	var jobs []database.FiscalJob
	if err := query.Order("id").Limit(1).Find(&jobs).Error; err != nil || len(jobs) == 0 {
		return nil, err
	}
	return &jobs[0], nil
}

// claimJobEnvironment records where an issue job is about to issue. The setup may
// have changed since it was queued, and another job may issue the bill's invoice
// there by now: then this one ends, or the bill would get two.
func (s *Service) claimJobEnvironment(ctx context.Context, job database.FiscalJob, environment string) *JobOutcome {
	if job.Environment != nil && *job.Environment == environment {
		return nil
	}
	if job.Environment == nil && environment == environmentSandbox &&
		attemptedProviderReceiptID(job) != "" && job.AttemptedEnvironment == nil {
		return nil // the number may be a real invoice, so the job keeps holding up others
	}
	reissueOf := uint(0)
	if job.ReissueOfReceiptID != nil {
		reissueOf = *job.ReissueOfReceiptID
	}
	var others int64
	err := s.db.WithContext(ctx).Model(&database.FiscalJob{}).
		Where("id <> ? AND bill_id = ? AND action = ? AND COALESCE(reissue_of_receipt_id, 0) = ?",
			job.ID, job.BillID, job.Action, reissueOf).
		Where("CASE WHEN COALESCE(environment, '') = ? THEN ? ELSE ? END = ?",
			environmentSandbox, environmentSandbox, environmentProduction, environment).
		Count(&others).Error
	if err == nil && others == 0 {
		err = s.db.WithContext(ctx).Model(&database.FiscalJob{}).Where("id = ?", job.ID).
			Update("environment", environment).Error
	}
	if others > 0 || isDuplicateKeyError(err) {
		return &JobOutcome{
			TerminalStatus: database.FiscalStatusCancelled,
			ErrorCode:      "invoice_already_queued",
			ErrorMessage:   "the invoice setup changed, and another job issues the invoice of this bill since",
		}
	}
	if err != nil {
		return &JobOutcome{Retryable: true, ErrorCode: "issue_job_lookup_failed", ErrorMessage: err.Error()}
	}
	return nil
}
