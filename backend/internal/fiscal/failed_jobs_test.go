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
