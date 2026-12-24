package fiscal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// TestIssueCreditNoteDeferred_CreatesBillScopedPendingJob: with NO authorized
// issue receipt yet, the refund path must persist a deferred credit-note job
// (receipt_id NULL, bill-scoped idempotency key, extended retry budget)
// instead of silently dropping the nota de crédito.
func TestIssueCreditNoteDeferred_CreatesBillScopedPendingJob(t *testing.T) {
	db := newFiscalTestDB(t)
	bill := database.Bill{BusinessID: 1, BillNumber: "B-defer-1",
		TotalAmount: 1000, PaidAmount: 1000, Status: database.BillStatusPaid}
	require.NoError(t, db.Create(&bill).Error)
	settings := database.BusinessFiscalSettings{BusinessID: 1, Country: "AR",
		Provider: "arca", Environment: "sandbox", Mode: database.FiscalModeAutomaticNonBlocking}
	require.NoError(t, db.Create(&settings).Error)

	svc := NewService(db, NewProviderRegistry())
	require.NoError(t, svc.IssueCreditNoteDeferred(context.Background(), 1, bill.ID, 400, "payment:7", "refund"))

	var job database.FiscalJob
	require.NoError(t, db.Where("bill_id = ? AND action = ?", bill.ID, ActionCreditNote).First(&job).Error)
	require.Nil(t, job.ReceiptID, "deferred job carries no receipt reference yet")
	require.Equal(t, database.FiscalStatusPending, job.Status)
	require.Equal(t, deferredCreditNoteMaxAttempts, job.MaxAttempts)
	require.NotNil(t, job.CreditAmountCents)
	require.Equal(t, int64(400), *job.CreditAmountCents)

	// Same discriminator retries are a no-op (idempotency).
	require.NoError(t, svc.IssueCreditNoteDeferred(context.Background(), 1, bill.ID, 400, "payment:7", "refund"))
	var count int64
	require.NoError(t, db.Model(&database.FiscalJob{}).
		Where("bill_id = ? AND action = ?", bill.ID, ActionCreditNote).Count(&count).Error)
	require.Equal(t, int64(1), count)
}

// TestProcessCreditNoteJob_NilReceipt_RetriesUntilIssueAuthorizes: a deferred
// job processed BEFORE the issue receipt authorizes must come back retryable
// (awaiting_issue_receipt), never failed_permanent.
func TestProcessCreditNoteJob_NilReceipt_RetriesUntilIssueAuthorizes(t *testing.T) {
	db := newFiscalTestDB(t)
	bill := database.Bill{BusinessID: 1, BillNumber: "B-defer-2",
		TotalAmount: 1000, PaidAmount: 1000, Status: database.BillStatusPaid}
	require.NoError(t, db.Create(&bill).Error)
	settings := database.BusinessFiscalSettings{BusinessID: 1, Country: "AR",
		Provider: "arca", Environment: "sandbox", Mode: database.FiscalModeAutomaticNonBlocking}
	require.NoError(t, db.Create(&settings).Error)
	business := database.Business{Name: "Deferred SA"}
	require.NoError(t, db.Create(&business).Error)

	amount := int64(400)
	job := database.FiscalJob{BusinessID: 1, SettingsID: settings.ID, BillID: bill.ID,
		Action: ActionCreditNote, IdempotencyKey: "business:1:bill:1:action:credit_note_deferred:payment:7",
		CreditAmountCents: &amount, Status: database.FiscalStatusPending,
		MaxAttempts: deferredCreditNoteMaxAttempts, CreatedBy: "system"}
	require.NoError(t, db.Create(&job).Error)

	svc := NewService(db, NewProviderRegistry())
	outcome, err := svc.processCreditNoteJob(context.Background(), job, &JobContext{
		Bill: bill, Settings: settings, Business: business,
	}, nil /* provider never reached: no authorized issue receipt */)
	require.NoError(t, err)
	require.True(t, outcome.Retryable, "must retry until the issue receipt authorizes")
	require.Empty(t, outcome.TerminalStatus)
	require.Equal(t, "awaiting_issue_receipt", outcome.ErrorCode)
}

// TestProcessCreditNoteJob_NilReceipt_NothingLeftToCredit: a refund larger than
// an invoice that already matches what the bill holds needs no credit note.
func TestProcessCreditNoteJob_NilReceipt_NothingLeftToCredit(t *testing.T) {
	db := newFiscalTestDB(t)
	bill := database.Bill{BusinessID: 1, BillNumber: "B-defer-3",
		TotalAmount: 1000, PaidAmount: 1000, Status: database.BillStatusPaid}
	require.NoError(t, db.Create(&bill).Error)
	settings := database.BusinessFiscalSettings{BusinessID: 1, Country: "AR",
		Provider: "arca", Environment: "sandbox", Mode: database.FiscalModeAutomaticNonBlocking}
	require.NoError(t, db.Create(&settings).Error)
	business := database.Business{Name: "Deferred SA"}
	require.NoError(t, db.Create(&business).Error)

	receipt := database.FiscalReceipt{BusinessID: 1, SettingsID: settings.ID,
		BillID: bill.ID, Action: ActionIssueReceipt,
		Status: database.FiscalStatusAuthorized, TotalAmountCents: 1000}
	require.NoError(t, db.Create(&receipt).Error)

	amount := int64(1500) // exceeds the 1000-cent original receipt
	job := database.FiscalJob{BusinessID: 1, SettingsID: settings.ID, BillID: bill.ID,
		Action: ActionCreditNote, IdempotencyKey: "business:1:bill:1:action:credit_note_deferred:payment:8",
		CreditAmountCents: &amount, Status: database.FiscalStatusPending,
		MaxAttempts: deferredCreditNoteMaxAttempts, CreatedBy: "system"}
	require.NoError(t, db.Create(&job).Error)

	svc := NewService(db, NewProviderRegistry())
	outcome, err := svc.processCreditNoteJob(context.Background(), job, &JobContext{
		Bill: bill, Settings: settings, Business: business,
	}, nil)
	require.NoError(t, err)
	require.False(t, outcome.Retryable)
	require.Equal(t, database.FiscalStatusCancelled, outcome.TerminalStatus)
	require.Equal(t, "credit_note_not_needed", outcome.ErrorCode)
}

type creditAmountProvider struct {
	Provider
	amounts []int64
}

func (p *creditAmountProvider) IssueCreditNote(_ context.Context, input CreditNoteInput) (*ReceiptResult, error) {
	p.amounts = append(p.amounts, input.AmountCents)
	return &ReceiptResult{Status: database.FiscalStatusAuthorized, ProviderReceiptID: "NC-1"}, nil
}

// A refund takes cancelled dishes off the bill. An invoice issued after it
// leaves them out, and the waiting credit note must not take them out again.
func TestDeferredCreditNoteCreditsWhatTheInvoiceHasTooMuch(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		invoice, paid, refunded int64
		credited                []int64
	}{
		{"cancelled part already left out", 4000, 4000, 2000, nil},
		{"everything refunded, cancelled part left out", 4000, 0, 6000, []int64{4000}},
		{"nothing was cancelled", 6000, 4000, 2000, []int64{2000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newFiscalTestDB(t)
			bill := database.Bill{BusinessID: 1, BillNumber: "B-cancelled", TotalAmount: tc.invoice, PaidAmount: tc.paid, Status: database.BillStatusPaid}
			require.NoError(t, db.Create(&bill).Error)
			settings := database.BusinessFiscalSettings{BusinessID: 1, Country: "AR", Provider: "arca", Environment: "sandbox", Mode: database.FiscalModeAutomaticNonBlocking}
			require.NoError(t, db.Create(&settings).Error)
			require.NoError(t, db.Create(&database.FiscalReceipt{BusinessID: 1, SettingsID: settings.ID, BillID: bill.ID,
				Action: ActionIssueReceipt, Status: database.FiscalStatusAuthorized, TotalAmountCents: tc.invoice}).Error)
			svc := NewService(db, NewProviderRegistry())
			require.NoError(t, svc.IssueCreditNoteDeferred(context.Background(), 1, bill.ID, tc.refunded, "payment:9", "refund"))
			var job database.FiscalJob
			require.NoError(t, db.Where("action = ?", ActionCreditNote).First(&job).Error)

			provider := &creditAmountProvider{}
			outcome, err := svc.processCreditNoteJob(context.Background(), job, &JobContext{Bill: bill, Settings: settings, Business: database.Business{Name: "SA"}}, provider)
			require.NoError(t, err)
			require.Equal(t, tc.credited, provider.amounts)
			if tc.credited == nil {
				require.Equal(t, database.FiscalStatusCancelled, outcome.TerminalStatus)
				return
			}
			require.Equal(t, database.FiscalStatusAuthorized, outcome.TerminalStatus)
			require.NoError(t, db.First(&job, job.ID).Error)
			require.Equal(t, tc.credited[0], *job.CreditAmountCents)
		})
	}
}

func TestRefundedBillThatOwesNothingIsNotInvoiced(t *testing.T) {
	svc := NewService(newFiscalTestDB(t), NewProviderRegistry())
	jobCtx := &JobContext{Bill: database.Bill{ID: 1, BusinessID: 1, Status: database.BillStatusPaid}}
	job := database.FiscalJob{BusinessID: 1, BillID: 1, Action: ActionIssueReceipt}
	for name, process := range map[string]func(context.Context, database.FiscalJob, *JobContext, Provider) (*JobOutcome, error){
		"invoice": svc.processIssueJob, "credit note": svc.processCreditNoteJob,
	} {
		outcome, err := process(context.Background(), job, jobCtx, nil)
		require.NoError(t, err, name)
		require.Equal(t, database.FiscalStatusCancelled, outcome.TerminalStatus, name)
	}
}

type statusProvider struct {
	Provider
	status *ReceiptStatus
	err    error
}

func (p statusProvider) GetStatus(context.Context, string) (*ReceiptStatus, error) {
	return p.status, p.err
}

// The tax authority may have authorized an invoice whose answer was lost. The
// jobs of a bill that was then refunded in full must not end as if there were
// none.
func TestAttemptedInvoiceIsReconciledBeforeNothingToInvoice(t *testing.T) {
	const pending, cancelled, failed = database.FiscalStatusPending, database.FiscalStatusCancelled, database.FiscalStatusFailedPermanent
	for _, tc := range []struct {
		name       string
		provider   statusProvider
		issue      database.FiscalStatus // pending means it is retried
		creditNote database.FiscalStatus
	}{
		{"authorized", statusProvider{status: &ReceiptStatus{Status: database.FiscalStatusAuthorized}}, failed, pending},
		{"rejected", statusProvider{status: &ReceiptStatus{Status: database.FiscalStatusRejected}}, cancelled, cancelled},
		{"not found yet", statusProvider{status: &ReceiptStatus{Status: database.FiscalStatusFailedRetryable}}, pending, pending},
		{"unreachable", statusProvider{err: errors.New("timeout")}, pending, pending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newFiscalTestDB(t)
			attempt := "6-3-44"
			issue := database.FiscalJob{BusinessID: 1, SettingsID: 1, BillID: 1, Action: ActionIssueReceipt, IdempotencyKey: "issue",
				Status: pending, AttemptedProviderReceiptID: &attempt}
			creditNote := database.FiscalJob{BusinessID: 1, SettingsID: 1, BillID: 1, Action: ActionCreditNote, IdempotencyKey: "note", Status: pending}
			require.NoError(t, db.Create(&issue).Error)
			require.NoError(t, db.Create(&creditNote).Error)
			svc := NewService(db, NewProviderRegistry())
			jobCtx := &JobContext{Bill: database.Bill{ID: 1, BusinessID: 1, Status: database.BillStatusPaid}}
			require.Equal(t, pending, statusAfter(t, svc.processCreditNoteJob, creditNote, jobCtx, tc.provider), "the invoice is not decided yet")

			got := statusAfter(t, svc.processIssueJob, issue, jobCtx, tc.provider)
			require.Equal(t, tc.issue, got)
			require.NoError(t, db.Model(&issue).Update("status", got).Error)
			require.Equal(t, tc.creditNote, statusAfter(t, svc.processCreditNoteJob, creditNote, jobCtx, tc.provider))
		})
	}
}

func statusAfter(t *testing.T, process func(context.Context, database.FiscalJob, *JobContext, Provider) (*JobOutcome, error),
	job database.FiscalJob, jobCtx *JobContext, provider Provider) database.FiscalStatus {
	t.Helper()
	outcome, err := process(context.Background(), job, jobCtx, provider)
	require.NoError(t, err)
	if outcome.Retryable {
		return database.FiscalStatusPending
	}
	return outcome.TerminalStatus
}

// The owner credited the invoice in full while the credit note of a refund was
// waiting. Nothing is left to credit, so nobody may be told to credit by hand.
func TestWaitingCreditNoteEndsOnceTheInvoiceIsCredited(t *testing.T) {
	w, db, prov := newTestFiscalWorker(t)
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	authorizedCreditStub(prov)
	seedPaidBill(t, db, 1, 1, 2400)
	settingsID := seedReadySettings(t, db, 1)
	require.NoError(t, NewService(db, NewProviderRegistry()).IssueCreditNoteDeferred(context.Background(), 1, 1, 2400, "payment:7", "refund"))
	// Its last try, after the manual credit.
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("action = ?", ActionCreditNote).
		Updates(map[string]interface{}{"attempts": deferredCreditNoteMaxAttempts - 1, "next_attempt_at": w.now().Add(time.Hour)}).Error)
	createFiscalReceiptWithStatus(t, db, 1, 1, settingsID, 1, database.FiscalStatusAuthorized)
	receiptID := uint(1)
	manualID := enqueueJob(t, db, 1, 1, ActionCreditNote, &receiptID)
	_, err := w.ProcessDue(context.Background())
	require.NoError(t, err)
	var receipt database.FiscalReceipt
	require.NoError(t, db.First(&receipt, receiptID).Error)
	require.Equal(t, database.FiscalStatusCredited, receipt.Status)

	require.NoError(t, db.Model(&database.FiscalJob{}).Where("id <> ?", manualID).Update("next_attempt_at", nil).Error)
	_, err = w.ProcessDue(context.Background())
	require.NoError(t, err)
	var waiting database.FiscalJob
	require.NoError(t, db.Where("id <> ?", manualID).First(&waiting).Error)
	require.Equal(t, database.FiscalStatusCancelled, waiting.Status)
	require.Equal(t, "credit_note_not_needed", strValue(waiting.LastErrorCode))
	var alerts int64
	require.NoError(t, db.Model(&database.OperationalAlert{}).Count(&alerts).Error)
	require.Zero(t, alerts)
}

// A credited invoice only ends the waiting note of its bill when no other
// invoice exists or can still come.
func TestWaitingCreditNoteCreditsANewerInvoice(t *testing.T) {
	const wait, done = database.FiscalStatusPending, database.FiscalStatusCancelled
	attempt := "6-3-44"
	for _, tc := range []struct {
		name          string
		issue         database.FiscalStatus
		attempt       *string // of the issue job
		noteAttempt   *string
		before, after database.FiscalStatus // without and with the newer invoice
	}{
		{"being issued", database.FiscalStatusPending, nil, nil, wait, database.FiscalStatusAuthorized},
		{"retried", database.FiscalStatusFailedRetryable, nil, nil, wait, database.FiscalStatusAuthorized},
		{"answer lost", database.FiscalStatusFailedPermanent, &attempt, nil, wait, database.FiscalStatusAuthorized},
		{"failed before it was sent", database.FiscalStatusFailedPermanent, nil, nil, done, database.FiscalStatusAuthorized},
		{"issued", database.FiscalStatusAuthorized, nil, nil, done, database.FiscalStatusAuthorized},
		{"note already sent", database.FiscalStatusAuthorized, nil, &attempt, wait, database.FiscalStatusAuthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newFiscalTestDB(t)
			createFiscalReceiptWithStatus(t, db, 1, 1, 1, 1, database.FiscalStatusCredited)
			require.NoError(t, db.Create(&database.FiscalJob{BusinessID: 1, SettingsID: 1, BillID: 1, Action: ActionIssueReceipt,
				IdempotencyKey: "issue", Status: tc.issue, AttemptedProviderReceiptID: tc.attempt}).Error)
			amount := int64(2400)
			note := database.FiscalJob{BusinessID: 1, SettingsID: 1, BillID: 1, Action: ActionCreditNote, IdempotencyKey: "note",
				Status: wait, CreditAmountCents: &amount, AttemptedProviderReceiptID: tc.noteAttempt}
			require.NoError(t, db.Create(&note).Error)
			svc := NewService(db, NewProviderRegistry())
			provider := &creditAmountProvider{}
			jobCtx := &JobContext{Bill: database.Bill{ID: 1, BusinessID: 1, Status: database.BillStatusPaid, TotalAmount: 2400}}
			require.Equal(t, tc.before, statusAfter(t, svc.processCreditNoteJob, note, jobCtx, provider))
			require.Empty(t, provider.amounts)

			createFiscalReceiptWithStatus(t, db, 2, 1, 1, 1, database.FiscalStatusAuthorized)
			require.Equal(t, tc.after, statusAfter(t, svc.processCreditNoteJob, note, jobCtx, provider))
			require.Equal(t, []int64{2400}, provider.amounts)
		})
	}
}
