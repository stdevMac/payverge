//go:build integration_postgres

package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	operational_alerts "github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

// A transfer that could not be recorded shares the alert of its bill with the
// refund for a cancelled dish, whichever came first. Refusing the transfer again
// keeps the refund. Once an order that waited uses the money up, recording the
// transfer ends the alert.
func TestRefusedTransferBesideARefund_Postgres(t *testing.T) {
	v := newLockVenue(t)
	ctx, alerts := context.Background(), operational_alerts.NewService(database.GetDB())
	for name, transferFirst := range map[string]bool{"transfer first": true, "refund first": false} {
		t.Run(name, func(t *testing.T) {
			w := &waitingOrderBill{svc: NewDeliveryService(database.GetDB(), nil), bill: database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: v.table(t).ID}}
			require.NoError(t, database.CreateBill(&w.bill, nil))
			dish := w.addWaiting(t, 20)
			w.setStatus(t, dish, database.OrderStatusApproved)
			w.waiting = w.addWaiting(t, 58)
			require.NoError(t, w.svc.db.Model(&database.Bill{}).Where("id = ?", w.bill.ID).
				Updates(map[string]any{"paid_amount": 1500, "status": database.BillStatusPartial}).Error)
			refused := func() { require.NoError(t, alerts.CreateCryptoSettlementReviewAlert(ctx, w.bill, "0xabc", nil)) }

			if transferFirst {
				refused()
			}
			w.setStatus(t, dish, database.OrderStatusOrderCancelled)
			w.is(t, database.BillStatusPartial, 0, 1500)
			refused()
			if transferFirst {
				w.is(t, database.BillStatusPartial, 0, 1500)
			}
			w.setStatus(t, w.waiting, database.OrderStatusApproved)
			require.Len(t, w.alerts(t), 1)
			require.NoError(t, alerts.ResolveCryptoSettlementReview(ctx, w.bill, "0xabc"))
			w.is(t, database.BillStatusPartial, 5800, 0)
		})
	}
}
