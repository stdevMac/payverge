package fiscal

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// An invoice that the tax authority refuses for good leaves no receipt. It must
// still show up where the operator looks, and be retried from there.
func TestListReceiptsPage_ShowsInvoicesThatFailedForGood(t *testing.T) {
	ctx := context.Background()
	w, db, prov := newTestFiscalWorker(t)
	refused := true
	prov.IssueFn = func(_ context.Context, in IssueInput) (*ReceiptResult, error) {
		if refused {
			require.NoError(t, in.OnAttempt("6-3-1"))
			return nil, fmt.Errorf("arca rejected the CUIT: %w", ErrPermanent)
		}
		require.Equal(t, "6-3-1", in.AttemptedProviderReceiptID, "the number already sent is looked up first")
		return &ReceiptResult{Status: StatusAuthorized, ProviderReceiptID: "6-3-1", AuthCode: "CAE", ReceiptNumber: "1", ReceiptType: "factura_b"}, nil
	}
	seedPaidBill(t, db, 1, 1, 12100)
	seedReadySettings(t, db, 1)
	svc := NewService(db, NewProviderRegistry())
	require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
	drain(t, w)

	list := func(params ListReceiptsParams) *ReceiptsPage {
		params.BusinessID, params.PageSize = 1, 1
		page, err := svc.ListReceiptsPage(ctx, params)
		require.NoError(t, err)
		return page
	}
	page := list(ListReceiptsParams{NeedsAttention: true})
	require.Zero(t, page.Total)
	require.Equal(t, int64(1), page.FailedJobsTotal)
	require.Len(t, page.FailedJobs, 1)
	failed := page.FailedJobs[0]
	require.Equal(t, "PV-worker-test", failed.BillNumber)
	require.Equal(t, 121.0, failed.Amount)
	require.Contains(t, failed.ErrorMessage, "arca rejected the CUIT")
	require.Equal(t, "6-3-1", failed.Voucher)

	for want, params := range map[int64][]ListReceiptsParams{
		1: {{Status: "failed_retryable,failed_permanent"}, {NeedsAttention: true, Q: "pv-worker"}, {NeedsAttention: true, Page: 2}},
		0: {{}, {Status: "authorized"}, {NeedsAttention: true, ReceiptType: "factura_b"}, {NeedsAttention: true, Q: "other"},
			{NeedsAttention: true, End: ptrTime(time.Now().Add(-48 * time.Hour))}},
	} {
		for _, p := range params {
			require.Equal(t, want, list(p).FailedJobsTotal, "%+v", p)
		}
	}
	other, err := svc.ListReceiptsPage(ctx, ListReceiptsParams{BusinessID: 2, NeedsAttention: true})
	require.NoError(t, err)
	require.Zero(t, other.FailedJobsTotal)
	require.Contains(t, issuableRowFor(t, db).LastErrorMessage, "arca rejected the CUIT")

	require.Error(t, svc.RetryFailedJob(ctx, 2, failed.ID, "manager"), "another venue's job")
	refused = false
	require.NoError(t, svc.RetryFailedJob(ctx, 1, failed.ID, "manager"))
	require.ErrorIs(t, svc.RetryFailedJob(ctx, 1, failed.ID, "manager"), ErrReceiptNotRetryable)
	drain(t, w)
	require.Len(t, billInvoices(t, db), 1)
	require.Zero(t, list(ListReceiptsParams{NeedsAttention: true}).FailedJobsTotal)
	require.Empty(t, issuableRowFor(t, db).LastErrorMessage)
}

func ptrTime(v time.Time) *time.Time { return &v }

func TestFailedCreditNoteAndCorrectedInvoiceNeedAttention(t *testing.T) {
	testFailedJobsNeedAttention(t, newFiscalTestDB(t))
}

func testFailedJobsNeedAttention(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	w, db, prov, svc := newInvoicedBillOn(t, db, false)
	attention := func() []FailedJob {
		page, err := svc.ListReceiptsPage(ctx, ListReceiptsParams{BusinessID: 1, NeedsAttention: true})
		require.NoError(t, err)
		require.Len(t, page.FailedJobs, int(page.FailedJobsTotal))
		return page.FailedJobs
	}
	credit, issue := prov.CreditFn, prov.IssueFn
	prov.CreditFn = func(context.Context, CreditNoteInput) (*ReceiptResult, error) { return nil, ErrPermanent }
	prov.IssueFn = func(context.Context, IssueInput) (*ReceiptResult, error) { return nil, ErrPermanent }

	require.NoError(t, svc.IssueManualCreditNote(ctx, 1, 1, 100, "part", "owner"))
	drain(t, w)
	require.Len(t, attention(), 1)
	require.Equal(t, 1.0, attention()[0].Amount)
	failedCredit := attention()[0].ID

	// The rest is credited, so the failed one no longer fits.
	prov.CreditFn = credit
	require.NoError(t, svc.IssueManualCreditNote(ctx, 1, 1, 12050, "most", "owner"))
	drain(t, w)
	require.ErrorIs(t, svc.RetryFailedJob(ctx, 1, failedCredit, "owner"), ErrCreditNoteExceedsReceipt)
	require.NoError(t, svc.IssueManualCreditNote(ctx, 1, 1, 50, "rest", "owner"))
	drain(t, w)
	require.Empty(t, attention(), "the invoice is credited in full")

	require.NoError(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", nil))
	drain(t, w)
	require.Len(t, attention(), 1, "the credited invoice does not hide the failed new one")
	require.True(t, issuableRowFor(t, db).Reissuable)
	prov.IssueFn = issue
	require.NoError(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", nil), "the drawer revives the failed job")
	drain(t, w)
	require.Empty(t, attention())
	invoices := billInvoices(t, db)
	require.Len(t, invoices, 2)
	require.Equal(t, database.FiscalStatusAuthorized, invoices[1].Status)
}

// refundedAfterFailure returns a bill whose invoice failed for good and that was
// then refunded in full and voided, with the credit note of the refund given up.
func refundedAfterFailure(t *testing.T, attempt string) (*FiscalWorker, *gorm.DB, *stubProvider, *Service) {
	t.Helper()
	ctx := context.Background()
	w, db, prov := newTestFiscalWorker(t)
	prov.IssueFn = func(_ context.Context, in IssueInput) (*ReceiptResult, error) {
		if attempt != "" {
			require.NoError(t, in.OnAttempt(attempt))
		}
		return nil, ErrPermanent
	}
	seedPaidBill(t, db, 1, 1, 5000)
	seedReadySettings(t, db, 1)
	svc := NewService(db, NewProviderRegistry())
	require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
	drain(t, w)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").
		Updates(map[string]interface{}{"paid_amount": 0, "status": database.BillStatusVoided}).Error)
	require.NoError(t, svc.IssueCreditNoteDeferred(ctx, 1, 1, 5000, "payment:7", "system"))
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("action = ?", ActionCreditNote).
		Updates(map[string]interface{}{"status": database.FiscalStatusFailedPermanent, "last_error_code": "awaiting_issue_receipt"}).Error)
	return w, db, prov, svc
}

func failedJobsOf(t *testing.T, svc *Service) []FailedJob {
	t.Helper()
	page, err := svc.ListReceiptsPage(context.Background(), ListReceiptsParams{BusinessID: 1, NeedsAttention: true})
	require.NoError(t, err)
	require.Len(t, page.FailedJobs, int(page.FailedJobsTotal))
	return page.FailedJobs
}

func TestFailedInvoiceOfARefundedBill(t *testing.T) {
	ctx := context.Background()
	w, db, prov, svc := refundedAfterFailure(t, "")
	require.Empty(t, failedJobsOf(t, svc), "nothing is to be invoiced or credited")
	prov.IssueFn = func(context.Context, IssueInput) (*ReceiptResult, error) {
		t.Fatal("no invoice for a bill that holds no money")
		return nil, nil
	}
	require.ErrorIs(t, svc.RetryFailedJob(ctx, 1, 1, "manager"), ErrBillNotPaid)

	// Requeued past the check, by a platform admin or a refund right after.
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("1 = 1").Update("status", database.FiscalStatusPending).Error)
	drain(t, w)
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("status = ?", database.FiscalStatusFailedRetryable).Update("next_attempt_at", nil).Error)
	drain(t, w)
	require.Empty(t, billInvoices(t, db))
	for _, job := range creditJobs(t, db) {
		require.Equal(t, database.FiscalStatusCancelled, job.Status, job.Action)
	}

	// Paid again after all: the failure matters once more.
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("id = 1").Update("status", database.FiscalStatusFailedPermanent).Error)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").
		Updates(map[string]interface{}{"paid_amount": 5000, "status": database.BillStatusPaid}).Error)
	require.Len(t, failedJobsOf(t, svc), 1)
	require.NoError(t, svc.RetryFailedJob(ctx, 1, 1, "manager"))
}

// The answer to a number already sent may have been lost. A retry looks it up
// also for a refunded bill, but never asks for another number.
func TestFailedInvoiceOfARefundedBill_NumberAlreadySent(t *testing.T) {
	for _, authorized := range []bool{true, false} {
		t.Run(fmt.Sprintf("authorized %v", authorized), func(t *testing.T) {
			w, db, prov, svc := refundedAfterFailure(t, "6-3-1")
			require.Len(t, failedJobsOf(t, svc), 2)
			prov.IssueFn = func(_ context.Context, in IssueInput) (*ReceiptResult, error) {
				require.Equal(t, "6-3-1", in.AttemptedProviderReceiptID)
				if !authorized {
					// As the ARCA provider does when the number does not exist there.
					err := in.OnAttempt("6-3-2")
					require.Error(t, err, "a new number")
					return nil, fmt.Errorf("record attempted voucher: %v", err)
				}
				return &ReceiptResult{Status: StatusAuthorized, ProviderReceiptID: "6-3-1", AuthCode: "CAE", ReceiptNumber: "1", ReceiptType: "factura_c"}, nil
			}
			require.NoError(t, svc.RetryFailedJob(context.Background(), 1, 1, "manager"))
			drain(t, w)
			if authorized {
				require.Len(t, billInvoices(t, db), 1)
				left := failedJobsOf(t, svc)
				require.Len(t, left, 1, "the invoice exists, so its credit note is still to be issued")
				require.Equal(t, ActionCreditNote, left[0].Action)
				return
			}
			require.Empty(t, billInvoices(t, db))
			require.Empty(t, failedJobsOf(t, svc))
		})
	}
}

func TestResolveFailedJob(t *testing.T) {
	ctx := context.Background()
	w, db, prov := newTestFiscalWorker(t)
	prov.IssueFn = func(_ context.Context, in IssueInput) (*ReceiptResult, error) {
		require.NoError(t, in.OnAttempt("6-3-1"))
		return nil, ErrPermanent
	}
	seedPaidBill(t, db, 1, 1, 5000)
	seedReadySettings(t, db, 1)
	svc := NewService(db, NewProviderRegistry())
	require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
	require.ErrorIs(t, svc.ResolveFailedJob(ctx, 1, 1, "manager"), ErrReceiptNotRetryable, "still queued")
	drain(t, w)
	require.Len(t, failedJobsOf(t, svc), 1)
	require.ErrorIs(t, svc.ResolveFailedJob(ctx, 2, 1, "manager"), gorm.ErrRecordNotFound, "another venue's job")

	require.NoError(t, svc.ResolveFailedJob(ctx, 1, 1, "maria"))
	require.Empty(t, failedJobsOf(t, svc))
	require.ErrorIs(t, svc.ResolveFailedJob(ctx, 1, 1, "maria"), ErrReceiptNotRetryable)
	require.ErrorIs(t, svc.RetryFailedJob(ctx, 1, 1, "maria"), ErrReceiptNotRetryable)
	var events []database.FiscalAuditEvent
	require.NoError(t, db.Where("event_type = ?", eventFailedJobResolved).Find(&events).Error)
	require.Len(t, events, 1)
	require.Equal(t, "maria", events[0].Actor)

	// Issued from the bill after all, the number already sent comes first.
	prov.IssueFn = func(_ context.Context, in IssueInput) (*ReceiptResult, error) {
		require.Equal(t, "6-3-1", in.AttemptedProviderReceiptID)
		return &ReceiptResult{Status: StatusAuthorized, ProviderReceiptID: "6-3-1", AuthCode: "CAE", ReceiptNumber: "1", ReceiptType: "factura_c"}, nil
	}
	require.NoError(t, svc.IssueReceipt(ctx, 1, 1, "maria"))
	drain(t, w)
	require.Len(t, billInvoices(t, db), 1)
}

// The payment is taken back before the invoice goes out, and the guest pays
// again: the bill still gets its invoice by itself.
func TestInvoiceOfABillPaidAgain(t *testing.T) {
	ctx := context.Background()
	for name, payAgain := range map[string]func(*gorm.DB, *Service) error{
		"after commit": func(_ *gorm.DB, svc *Service) error { return svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}) },
		"in the payment": func(db *gorm.DB, _ *Service) error {
			var bill database.Bill
			if err := db.First(&bill, 1).Error; err != nil {
				return err
			}
			return EnqueueIssueJobInTx(db, &bill, nil, nil, "system")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, db, prov := newTestFiscalWorker(t)
			prov.IssueFn = func(context.Context, IssueInput) (*ReceiptResult, error) {
				return &ReceiptResult{Status: StatusAuthorized, ProviderReceiptID: "6-3-1", AuthCode: "CAE", ReceiptNumber: "1", ReceiptType: "factura_c"}, nil
			}
			seedPaidBill(t, db, 1, 1, 5000)
			seedReadySettings(t, db, 1)
			svc := NewService(db, NewProviderRegistry())
			require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
			paid := func(cents int64) {
				require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").Update("paid_amount", cents).Error)
			}
			paid(0)
			drain(t, w)
			require.Empty(t, billInvoices(t, db))

			paid(5000)
			require.NoError(t, payAgain(db, svc))
			drain(t, w)
			require.Len(t, billInvoices(t, db), 1)
			require.NoError(t, payAgain(db, svc))
			drain(t, w)
			require.Len(t, billInvoices(t, db), 1)
		})
	}
}

// Invoices and credit notes name the bill by the number staff know, not its id.
func TestReceiptListsShowTheNumberOnTheBill(t *testing.T) {
	_, db, _ := newTestFiscalWorker(t)
	seedPaidBill(t, db, 1, 1, 12100)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").Update("display_number", 42).Error)
	require.NoError(t, db.Create(&database.FiscalReceipt{
		BusinessID: 1, SettingsID: 1, BillID: 1, Country: "AR", Provider: "arca", Action: ActionIssueReceipt,
		ReceiptType: "factura_b", TotalAmountCents: 12100, Currency: "ARS", Status: database.FiscalStatusAuthorized,
	}).Error)
	svc := NewService(db, NewProviderRegistry())
	page, err := svc.ListReceiptsPage(context.Background(), ListReceiptsParams{BusinessID: 1, Q: "42"})
	require.NoError(t, err)
	require.Len(t, page.Receipts, 1)
	require.EqualValues(t, 42, *page.Receipts[0].BillDisplayNumber)
	receipts, err := NewRepository(db).ListReceipts(1, "", 10)
	require.NoError(t, err)
	require.Len(t, receipts, 1)
	require.EqualValues(t, 42, *receipts[0].BillDisplayNumber)
}
