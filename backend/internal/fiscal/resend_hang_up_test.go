package fiscal

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// "Send again" first ends the old delivery and then queues a new one. A browser
// that leaves in between must not end up with neither.
func TestResendReceiptQueuesTheInvoiceWhenTheBrowserHangsUpDuringCommit(t *testing.T) {
	db := newFiscalTestDBWithCustomer(t)
	svc := NewService(db, NewProviderRegistry()).WithDelivery(&stubDispatcher{})
	seedBillWithCustomer(t, db, 1, 1, 100, "guest@example.com", 12100)
	at := time.Now().Add(-time.Hour)
	rid := seedSweepReceipt(t, db, 1, 1, seedReadySettings(t, db, 1), database.FiscalStatusAuthorized, &at, &at)
	require.NoError(t, svc.ResendReceipt(context.Background(), 1, rid, "manager"))
	require.NoError(t, db.Model(&database.FiscalDeliveryTask{}).Where("receipt_id = ?", rid).
		Update("status", database.FiscalDeliveryStatusSucceeded).Error)

	browser, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	restore := testdb.HangUpDuringCommit(t, db, hangUp)
	err := svc.ResendReceipt(browser, 1, rid, "manager")
	restore()
	require.NoError(t, err)
	require.Error(t, browser.Err(), "the browser hung up")

	var statuses []string
	require.NoError(t, db.Model(&database.FiscalDeliveryTask{}).Where("receipt_id = ?", rid).Pluck("status", &statuses).Error)
	require.NotEmpty(t, statuses)
	for _, status := range statuses {
		require.EqualValues(t, database.FiscalDeliveryStatusPending, status)
	}
}
