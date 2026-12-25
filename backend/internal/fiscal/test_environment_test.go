package fiscal

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// goLive moves the venue from the tax authority's test system to production, with
// the index of the production schema on the issue jobs.
func goLive(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`DROP INDEX IF EXISTS idx_fiscal_jobs_bill_issue_unique`).Error)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX idx_fiscal_jobs_bill_issue_unique
		ON fiscal_jobs (bill_id, action, COALESCE(reissue_of_receipt_id, 0), (COALESCE(environment, '') = 'sandbox'))
		WHERE action = 'issue_receipt'`).Error)
	setEnvironment(t, db, environmentProduction)
}

func setEnvironment(t *testing.T, db *gorm.DB, environment string) {
	t.Helper()
	require.NoError(t, db.Model(&database.BusinessFiscalSettings{}).Where("business_id = 1").
		Update("environment", environment).Error)
}

func issueJobs(t *testing.T, db *gorm.DB) (out []database.FiscalJob) {
	t.Helper()
	require.NoError(t, db.Where("action = ?", ActionIssueReceipt).Order("id").Find(&out).Error)
	return out
}

func TestBillInvoicedInTheTestSystemGetsARealInvoice(t *testing.T) {
	testRealInvoiceAfterATestOne(t, newFiscalTestDB(t))
}

func testRealInvoiceAfterATestOne(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	w, db, _, svc := newInvoicedBillOn(t, db, false)
	require.Equal(t, uint(1), *issuableRowFor(t, db).ExistingReceiptID)
	require.ErrorIs(t, svc.IssueReceipt(ctx, 1, 1, "manager"), ErrReceiptAlreadyIssued)
	require.Equal(t, environmentSandbox, *issueJobs(t, db)[0].Environment)

	goLive(t, db)
	require.Nil(t, issuableRowFor(t, db).ExistingReceiptID)
	require.NoError(t, svc.IssueReceipt(ctx, 1, 1, "manager"))
	drain(t, w)
	invoices := billInvoices(t, db)
	require.Len(t, invoices, 2, "the real invoice is a document of its own")
	require.Equal(t, environmentProduction, *invoices[1].Environment)
	require.Equal(t, invoices[1].ID, *issuableRowFor(t, db).ExistingReceiptID)

	// The bill now has its one invoice, on every path and in either system.
	var bill database.Bill
	require.NoError(t, db.First(&bill, 1).Error)
	for _, environment := range []string{environmentProduction, environmentSandbox} {
		setEnvironment(t, db, environment)
		require.ErrorIs(t, svc.IssueReceipt(ctx, 1, 1, "manager"), ErrReceiptAlreadyIssued)
		require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
		require.NoError(t, EnqueueIssueJobInTx(db, &bill, nil, nil, "system"))
	}
	drain(t, w)
	require.Len(t, billInvoices(t, db), 2)
	require.Len(t, issueJobs(t, db), 2)
}

func TestInvoiceOfUnknownOrRealEnvironmentStillBlocks(t *testing.T) {
	for name, environment := range map[string]any{"unknown": nil, "production": environmentProduction} {
		t.Run(name, func(t *testing.T) {
			w, db, _, svc := newInvoicedBill(t, false)
			require.NoError(t, db.Model(&database.FiscalReceipt{}).Where("id = 1").Update("environment", environment).Error)
			require.NoError(t, db.Model(&database.FiscalJob{}).Where("id = 1").Update("environment", environment).Error)
			goLive(t, db)
			require.Equal(t, uint(1), *issuableRowFor(t, db).ExistingReceiptID)
			require.ErrorIs(t, svc.IssueReceipt(context.Background(), 1, 1, "manager"), ErrReceiptAlreadyIssued)
			require.NoError(t, svc.HandleBillPaid(context.Background(), BillPaidInput{BillID: 1}))
			drain(t, w)
			require.Len(t, billInvoices(t, db), 1)
			require.Len(t, issueJobs(t, db), 1)
		})
	}
}

// A job from before the upgrade, or from before going live, is queued next to the
// real one: only one of them may issue.
func TestJobQueuedBeforeGoingLive(t *testing.T) {
	ctx := context.Background()
	w, db, prov, svc := newInvoicedBill(t, false)
	require.NoError(t, db.Where("1 = 1").Delete(&database.FiscalReceipt{}).Error)
	pending := map[string]any{"status": database.FiscalStatusPending, "receipt_id": nil, "produced_receipt_id": nil, "attempted_provider_receipt_id": nil}
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("id = 1").Updates(pending).Error)
	goLive(t, db)
	issued := 0
	issue := prov.IssueFn
	prov.IssueFn = func(ctx context.Context, in IssueInput) (*ReceiptResult, error) {
		issued++
		return issue(ctx, in)
	}
	require.NoError(t, svc.IssueReceipt(ctx, 1, 1, "manager"))
	require.Len(t, issueJobs(t, db), 2)
	drain(t, w)
	require.Equal(t, 1, issued)
	jobs := issueJobs(t, db)
	require.Equal(t, database.FiscalStatusCancelled, jobs[0].Status)
	require.Equal(t, "invoice_already_queued", *jobs[0].LastErrorCode)
	require.Equal(t, database.FiscalStatusAuthorized, jobs[1].Status)
}

func TestTestJobAloneIssuesInProductionAfterGoingLive(t *testing.T) {
	for name, environment := range map[string]any{"known": environmentSandbox, "unknown": nil} {
		t.Run(name, func(t *testing.T) {
			db := newFiscalTestDB(t)
			prov := &stubProvider{}
			w := NewFiscalWorker(db, &fakeFactory{provider: prov})
			w.WorkerID = "test-worker"
			seedPaidBill(t, db, 1, 1, 5000)
			seedReadySettings(t, db, 1)
			svc := NewService(db, NewProviderRegistry())
			require.NoError(t, svc.HandleBillPaid(context.Background(), BillPaidInput{BillID: 1}))
			require.NoError(t, db.Model(&database.FiscalJob{}).Where("id = 1").Update("environment", environment).Error)
			goLive(t, db)
			drain(t, w)
			job := issueJobs(t, db)[0]
			require.Equal(t, database.FiscalStatusAuthorized, job.Status)
			require.Equal(t, environmentProduction, *job.Environment)
		})
	}
}

// A refund credits the real invoice. While that is on its way, the note waits for
// it instead of taking the test invoice.
func TestRefundCreditsTheRealInvoiceNotTheTestOne(t *testing.T) {
	ctx := context.Background()
	w, db, prov, svc := newInvoicedBill(t, false)
	goLive(t, db)
	require.NoError(t, svc.IssueReceipt(ctx, 1, 1, "manager"))
	var bill database.Bill
	require.NoError(t, db.First(&bill, 1).Error)
	bill.PaidAmount -= 100
	require.NoError(t, db.Model(&bill).Update("paid_amount", bill.PaidAmount).Error)
	require.NoError(t, EnqueueRefundCreditNoteInTx(db, &bill, &database.Payment{ID: 5, Amount: 100}, "payment:5", "manager"))
	var note database.FiscalJob
	require.NoError(t, db.Where("action = ?", ActionCreditNote).First(&note).Error)
	require.Nil(t, note.ReceiptID)

	credited := ""
	prov.CreditFn = func(_ context.Context, in CreditNoteInput) (*ReceiptResult, error) {
		credited = strValue(in.OriginalReceipt.ProviderReceiptID)
		return &ReceiptResult{Status: StatusAuthorized, ProviderReceiptID: "8-3-1", AuthCode: "C", ReceiptNumber: "1", ReceiptType: "nota_de_credito_b"}, nil
	}
	require.NoError(t, db.Model(&note).Update("next_attempt_at", nil).Error)
	drain(t, w)
	require.NoError(t, db.Model(&note).Update("next_attempt_at", nil).Error)
	drain(t, w)
	require.Equal(t, strValue(billInvoices(t, db)[1].ProviderReceiptID), credited)
}

// Staff settle a failed invoice, or a retry works: its alert must not stay open.
func TestSettledFailedInvoiceClosesItsAlert(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*FiscalWorker, *gorm.DB, *stubProvider, *Service, func() database.OperationalAlertStatus) {
		w, db, prov := newTestFiscalWorker(t)
		require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
		prov.IssueFn = func(context.Context, IssueInput) (*ReceiptResult, error) { return nil, ErrPermanent }
		seedPaidBill(t, db, 1, 1, 5000)
		seedReadySettings(t, db, 1)
		svc := NewService(db, NewProviderRegistry())
		require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
		drain(t, w)
		status := func() database.OperationalAlertStatus {
			var alerts []database.OperationalAlert
			require.NoError(t, db.Find(&alerts).Error)
			require.Len(t, alerts, 1)
			return alerts[0].Status
		}
		require.Equal(t, database.OperationalAlertStatusOpen, status())
		return w, db, prov, svc, status
	}
	t.Run("resolved by hand", func(t *testing.T) {
		_, db, _, svc, status := setup(t)
		require.NoError(t, db.Create(&database.FiscalJob{BusinessID: 1, SettingsID: 1, BillID: 1, Action: ActionCreditNote,
			IdempotencyKey: "note", Status: database.FiscalStatusFailedPermanent}).Error)
		require.NoError(t, svc.ResolveFailedJob(ctx, 1, 1, "maria"))
		require.Equal(t, database.OperationalAlertStatusOpen, status(), "the credit note still needs attention")
		require.NoError(t, svc.ResolveFailedJob(ctx, 1, 2, "maria"))
		require.Equal(t, database.OperationalAlertStatusResolved, status())
	})
	t.Run("a retry works", func(t *testing.T) {
		w, _, prov, svc, status := setup(t)
		require.NoError(t, svc.RetryFailedJob(ctx, 1, 1, "maria"))
		require.Equal(t, database.OperationalAlertStatusOpen, status(), "not known yet")
		drain(t, w)
		require.Equal(t, database.OperationalAlertStatusOpen, status(), "failed again")
		prov.IssueFn = nil
		require.NoError(t, svc.RetryFailedJob(ctx, 1, 1, "maria"))
		drain(t, w)
		require.Equal(t, database.OperationalAlertStatusResolved, status())
	})
}
