//go:build integration_postgres

package fiscal

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// newFiscalPostgres is a database at the production schema with fiscal issuing
// switched on, which a new install has off.
func newFiscalPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	require.NoError(t, pg.DB.Model(&runtimecontrol.Control{}).
		Where("key = ?", runtimecontrol.ControlFiscal).Update("enabled", true).Error)
	return pg.DB
}

// The lists, the retry and the corrected invoice on PostgreSQL.
func TestReissueReceipt_Postgres(t *testing.T) {
	testReissueAfterAFullCreditNote(t, newFiscalPostgres(t))
}

func TestFailedJobsNeedAttention_Postgres(t *testing.T) {
	testFailedJobsNeedAttention(t, newFiscalPostgres(t))
}

// Two operators confirm at once: the bill gets one corrected invoice.
func TestReissueReceipt_PostgresConcurrentRequests(t *testing.T) {
	w, db, _, svc := newInvoicedBillOn(t, newFiscalPostgres(t), true)
	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = svc.ReissueReceipt(context.Background(), 1, 1, 1, "manager", nil)
		}()
	}
	wg.Wait()
	queued := 0
	for _, err := range errs {
		if err == nil {
			queued++
		} else {
			require.True(t, errors.Is(err, ErrReissueNotAllowed), "%v", err)
		}
	}
	require.Equal(t, 1, queued)
	drain(t, w)
	require.Len(t, billInvoices(t, db), 2)
}

// Retry and a new credit note of the same amount meet on one invoice. Both lock
// the invoice before the job, so neither is aborted as a deadlock victim.
func TestRetryFailedJob_PostgresNextToAManualCreditNote(t *testing.T) {
	ctx := context.Background()
	w, db, prov, svc := newInvoicedBillOn(t, newFiscalPostgres(t), false)
	prov.CreditFn = func(context.Context, CreditNoteInput) (*ReceiptResult, error) { return nil, ErrPermanent }
	require.NoError(t, svc.IssueManualCreditNote(ctx, 1, 1, 100, "first", "owner"))
	for round := 0; round < 20; round++ {
		drain(t, w)
		failed := failedJobsOf(t, svc)
		require.Len(t, failed, 1)
		var wg sync.WaitGroup
		var retryErr, creditErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			retryErr = svc.RetryFailedJob(ctx, 1, failed[0].ID, "manager")
		}()
		go func() {
			defer wg.Done()
			creditErr = svc.IssueManualCreditNote(ctx, 1, 1, 100, "", "owner")
		}()
		wg.Wait()
		if retryErr != nil {
			require.ErrorIs(t, retryErr, ErrReceiptNotRetryable)
		}
		if creditErr != nil {
			require.ErrorIs(t, creditErr, ErrCreditNoteAlreadyQueued)
		}
		require.True(t, retryErr == nil || creditErr == nil)
		require.Len(t, creditJobs(t, db), 2, "the invoice and one credit note")
	}
}

func TestFailedInvoiceOfARefundedBill_Postgres(t *testing.T) {
	db := newFiscalPostgres(t)
	seedPaidBill(t, db, 1, 1, 5000)
	settingsID := seedReadySettings(t, db, 1)
	require.NoError(t, db.Create(&database.FiscalJob{BusinessID: 1, SettingsID: settingsID, BillID: 1, Action: ActionIssueReceipt,
		IdempotencyKey: "issue", Status: database.FiscalStatusFailedPermanent}).Error)
	require.NoError(t, db.Create(&database.FiscalJob{BusinessID: 1, SettingsID: settingsID, BillID: 1, Action: ActionCreditNote,
		IdempotencyKey: "note", Status: database.FiscalStatusFailedPermanent}).Error)
	svc := NewService(db, NewProviderRegistry())
	require.Len(t, failedJobsOf(t, svc), 2)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").Update("paid_amount", 0).Error)
	require.Empty(t, failedJobsOf(t, svc))
	require.ErrorIs(t, svc.RetryFailedJob(context.Background(), 1, 1, "manager"), ErrBillNotPaid)
}

// The production index lets the real invoice in next to the test one, and only one.
func TestRealInvoiceAfterATestOne_Postgres(t *testing.T) {
	testRealInvoiceAfterATestOne(t, newFiscalPostgres(t))
}
