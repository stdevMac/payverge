//go:build integration_postgres

package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Staff record a payment on the bill of a called-off delivery and refund it at
// once. The refund lands while the payment is followed up: nothing is collected
// any more, so no alert asks for it.
func TestPaymentRefundedAtOnceRaisesNoDeliveryAlert_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	w := &waitingOrderBill{svc: NewDeliveryService(db, nil), bill: database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen}}
	require.NoError(t, database.CreateBill(&w.bill, nil))
	d := w.deliver(t, w.addWaiting(t, 29), 10)
	require.NoError(t, w.svc.CancelDeliveryOrder(d.ID, "closed", "owner"))
	bill := db.Model(&database.Bill{}).Where("id = ?", w.bill.ID)
	require.NoError(t, bill.Updates(map[string]any{"paid_amount": 1000, "status": database.BillStatusAbandoned}).Error)

	refund := db.Begin()
	defer refund.Rollback()
	require.NoError(t, refund.Model(&database.Bill{}).Where("id = ?", w.bill.ID).Update("paid_amount", 0).Error)
	followedUp := make(chan error, 1)
	go func() { followedUp <- w.svc.HandleDeliveryBillPaid(w.bill.ID) }()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.Raw(`SELECT COUNT(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting).Error
		return err == nil && waiting > 0
	}, 10*time.Second, 5*time.Millisecond)
	require.NoError(t, refund.Commit().Error)
	require.NoError(t, <-followedUp)
	require.Empty(t, w.alerts(t))
}
