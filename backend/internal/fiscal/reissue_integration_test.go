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
	"github.com/stdevmac/payverge/backend/internal/testperf"
)

func newFiscalPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	ctx := context.Background()
	pg, err := testperf.StartPostgres(ctx)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	require.NoError(t, pg.DB.AutoMigrate(
		&database.Business{}, &database.Table{}, &database.Bill{}, &database.Payment{}, &database.AlternativePayment{},
		&database.BusinessFiscalSettings{}, &database.FiscalReceipt{}, &database.FiscalJob{},
		&database.FiscalAuditEvent{}, &database.FiscalDeliveryTask{}, &database.OperationalAlert{},
	))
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
