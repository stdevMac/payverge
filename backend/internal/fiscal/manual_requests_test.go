package fiscal

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/require"
)

// The operator is told an invoice was queued only when one was. Automatic paths
// keep skipping silently (see the HandleBillPaid tests).
func TestServiceIssueReceipt_RefusesWhenFiscalIsOff(t *testing.T) {
	db := newFiscalTestDB(t)
	svc := NewService(db, NewProviderRegistry())
	createFiscalBill(t, db, 15, 15, database.BillStatusPaid, 2400)
	require.ErrorIs(t, svc.IssueReceipt(context.Background(), 15, 15, "manager"), ErrFiscalNotConfigured)

	createFiscalSettings(t, db, 15, database.FiscalModeOff)
	require.ErrorIs(t, svc.IssueReceipt(context.Background(), 15, 15, "manager"), ErrFiscalNotConfigured)
	require.Zero(t, countFiscalJobs(t, db))
}

func TestManualIssueRevivesRejectedAndCancelledJobs(t *testing.T) {
	for _, status := range []database.FiscalStatus{database.FiscalStatusRejected, database.FiscalStatusCancelled} {
		db := newFiscalTestDB(t)
		svc := NewService(db, NewProviderRegistry())
		createFiscalSettings(t, db, 1, database.FiscalModeManual)
		createFiscalBill(t, db, 7, 1, database.BillStatusPaid, 1200)
		require.NoError(t, svc.IssueReceipt(context.Background(), 1, 7, "owner"))
		require.NoError(t, db.Model(&database.FiscalJob{}).Where("bill_id = 7").Update("status", status).Error)

		require.NoError(t, svc.IssueReceipt(context.Background(), 1, 7, "owner"))
		var job database.FiscalJob
		require.NoError(t, db.First(&job).Error)
		require.Equal(t, database.FiscalStatusPending, job.Status, "from %s", status)
	}
}

func manualCreditFixture(t *testing.T) (*gorm.DB, *Service) {
	t.Helper()
	db := newFiscalTestDB(t)
	createFiscalReceiptWithStatus(t, db, 40, 4, 5, 44, database.FiscalStatusAuthorized) // total 2400
	return db, NewService(db, NewProviderRegistry())
}

func creditJobs(t *testing.T, db *gorm.DB) []database.FiscalJob {
	t.Helper()
	var jobs []database.FiscalJob
	require.NoError(t, db.Order("id").Find(&jobs).Error)
	return jobs
}

func TestManualCreditNote_SameAmountTwiceIsTwoNotes(t *testing.T) {
	db, svc := manualCreditFixture(t)
	ctx := context.Background()

	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "dialog-1", "owner"))
	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "dialog-1", "owner"), "a repeated request")
	require.Len(t, creditJobs(t, db), 1)
	require.ErrorIs(t, svc.IssueManualCreditNote(ctx, 4, 40, 500, "dialog-1", "owner"), ErrCreditNoteAlreadyQueued)

	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "dialog-2", "owner"))
	require.Len(t, creditJobs(t, db), 2)
	require.ErrorIs(t, svc.IssueManualCreditNote(ctx, 4, 40, 401, "dialog-3", "owner"), ErrCreditNoteExceedsReceipt)
	require.Len(t, creditJobs(t, db), 2)
}

// Clients that send no request id: the same amount again is refused while the
// first one runs, and is a new credit note once that one is authorized.
func TestManualCreditNote_WithoutRequestID(t *testing.T) {
	db, svc := manualCreditFixture(t)
	ctx := context.Background()
	legacy := int64(1000)
	receiptID := uint(40)
	require.NoError(t, db.Create(&database.FiscalJob{
		BusinessID: 4, SettingsID: 5, ReceiptID: &receiptID, BillID: 44, Action: ActionCreditNote,
		IdempotencyKey:    "business:4:receipt:40:action:credit_note:manual:1000", // written by v1.1.0
		CreditAmountCents: &legacy, Status: database.FiscalStatusPending, MaxAttempts: 5,
	}).Error)
	require.ErrorIs(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "", "owner"), ErrCreditNoteAlreadyQueued)

	require.NoError(t, db.Model(&database.FiscalJob{}).Where("1 = 1").Update("status", database.FiscalStatusAuthorized).Error)
	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "", "owner"))
	require.Len(t, creditJobs(t, db), 2)
}

func TestManualCreditNote_FullCredit(t *testing.T) {
	db, svc := manualCreditFixture(t)
	ctx := context.Background()
	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 0, "a", "owner"))
	require.ErrorIs(t, svc.IssueManualCreditNote(ctx, 4, 40, 0, "b", "owner"), ErrCreditNoteAlreadyQueued)
	jobs := creditJobs(t, db)
	require.Len(t, jobs, 1)
	require.Nil(t, jobs[0].CreditAmountCents)
	require.Equal(t, uint(40), *jobs[0].ReceiptID)
	require.Equal(t, "owner", jobs[0].CreatedBy)
}

// A credit note that failed for good is retried by crediting the same amount
// again. The voucher number it had reached is kept, so an authorization whose
// answer was lost is adopted rather than repeated.
func TestManualCreditNote_RevivesFailedOne(t *testing.T) {
	for _, status := range deadJobStatuses {
		t.Run(string(status), func(t *testing.T) {
			db, svc := manualCreditFixture(t)
			ctx := context.Background()
			require.NoError(t, svc.IssueCreditNote(ctx, 4, 40, 0, "", "manual", "owner")) // key written by v1.1.0
			attempted, reason := "8-1-9", "expired certificate"
			require.NoError(t, db.Model(&database.FiscalJob{}).Where("1 = 1").Updates(map[string]interface{}{
				"status": status, "attempts": 5, "attempted_provider_receipt_id": attempted, "last_error_message": reason,
			}).Error)

			require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 0, "again", "manager"))
			jobs := creditJobs(t, db)
			require.Len(t, jobs, 1)
			require.Equal(t, database.FiscalStatusPending, jobs[0].Status)
			require.Zero(t, jobs[0].Attempts)
			require.Nil(t, jobs[0].LastErrorMessage)
			require.Equal(t, attempted, *jobs[0].AttemptedProviderReceiptID)
		})
	}
}

// A refund's deferred credit note that gave up waiting is bound to the receipt
// when the operator credits its amount by hand.
func TestManualCreditNote_RevivesFailedDeferredRefund(t *testing.T) {
	db, svc := manualCreditFixture(t)
	ctx := context.Background()
	createFiscalSettings(t, db, 4, database.FiscalModeManual)
	require.NoError(t, svc.IssueCreditNoteDeferred(ctx, 4, 44, 700, "payment:9", "refund"))
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("1 = 1").Update("status", database.FiscalStatusFailedPermanent).Error)

	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 700, "x", "owner"))
	jobs := creditJobs(t, db)
	require.Len(t, jobs, 1)
	require.Equal(t, database.FiscalStatusPending, jobs[0].Status)
	require.Equal(t, uint(40), *jobs[0].ReceiptID)
}

// Reviving counts against the invoice like a new credit note does.
func TestManualCreditNote_ReviveKeepsOverCreditGuard(t *testing.T) {
	db, svc := manualCreditFixture(t)
	ctx := context.Background()
	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1500, "a", "owner"))
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("1 = 1").Update("status", database.FiscalStatusFailedPermanent).Error)
	require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "b", "owner"))

	require.ErrorIs(t, svc.IssueManualCreditNote(ctx, 4, 40, 1500, "c", "owner"), ErrCreditNoteExceedsReceipt)
	require.Equal(t, database.FiscalStatusFailedPermanent, creditJobs(t, db)[0].Status)
}

// The answer to a request that revived a failed credit note may be lost, and the
// dialog then sends the same request again. That must not credit twice.
func TestManualCreditNote_RepeatingTheRevivingRequestIsNoOp(t *testing.T) {
	setAll := func(t *testing.T, db *gorm.DB, status database.FiscalStatus) {
		t.Helper()
		require.NoError(t, db.Model(&database.FiscalJob{}).Where("1 = 1").Update("status", status).Error)
	}
	for name, enqueue := range map[string]func(*Service) error{
		"manual": func(svc *Service) error {
			return svc.IssueManualCreditNote(context.Background(), 4, 40, 1000, "a", "owner")
		},
		"deferred refund": func(svc *Service) error {
			return svc.IssueCreditNoteDeferred(context.Background(), 4, 44, 1000, "payment:9", "refund")
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, svc := manualCreditFixture(t)
			ctx := context.Background()
			createFiscalSettings(t, db, 4, database.FiscalModeManual)
			require.NoError(t, enqueue(svc))
			key := creditJobs(t, db)[0].IdempotencyKey
			setAll(t, db, database.FiscalStatusFailedPermanent)

			for _, status := range []database.FiscalStatus{database.FiscalStatusPending, database.FiscalStatusAuthorized} {
				require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "b", "owner"))
				require.Len(t, creditJobs(t, db), 1)
				setAll(t, db, status)
				require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "b", "owner"), "repeated while %s", status)
				require.ErrorIs(t, svc.IssueManualCreditNote(ctx, 4, 40, 500, "b", "owner"), ErrCreditNoteAlreadyQueued)
				jobs := creditJobs(t, db)
				require.Len(t, jobs, 1)
				require.Equal(t, status, jobs[0].Status)
				require.Equal(t, key, jobs[0].IdempotencyKey, "a retried refund finds its job by this key")
			}

			// It failed again: the same request retries it, still as one job.
			setAll(t, db, database.FiscalStatusFailedPermanent)
			require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "b", "owner"))
			require.Equal(t, database.FiscalStatusPending, creditJobs(t, db)[0].Status)
			require.Len(t, creditJobs(t, db), 1)

			require.NoError(t, svc.IssueManualCreditNote(ctx, 4, 40, 1000, "c", "owner"), "another request")
			require.Len(t, creditJobs(t, db), 2)
		})
	}
}

// The worker refuses to credit an invoice of an earlier setup, so the operator
// must not be told that the credit note is on its way.
func TestManualCreditNote_InvoiceOfAnEarlierSetup(t *testing.T) {
	const issuer = "20123456789" // of seedReadySettings
	for name, tc := range map[string]struct {
		environment, taxID string
		want               error
	}{
		"test invoice":         {"sandbox", issuer, ErrTestInvoice},
		"test, other tax id":   {"sandbox", "30111111118", ErrTestInvoice},
		"other tax id":         {"production", "30111111118", ErrInvoiceOfOtherIssuer},
		"of the current setup": {"production", issuer, nil},
	} {
		t.Run(name, func(t *testing.T) {
			db, svc := manualCreditFixture(t)
			seedReadySettings(t, db, 4)
			require.NoError(t, db.Model(&database.BusinessFiscalSettings{}).Where("business_id = 4").Update("environment", "production").Error)
			require.NoError(t, db.Model(&database.FiscalReceipt{}).Where("id = 40").
				Updates(map[string]interface{}{"environment": tc.environment, "issuer_tax_id": tc.taxID}).Error)
			require.ErrorIs(t, svc.IssueManualCreditNote(context.Background(), 4, 40, 0, "dialog", "owner"), tc.want)
			if tc.want != nil {
				require.Empty(t, creditJobs(t, db))
			}
		})
	}
}
