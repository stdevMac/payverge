package operational_alerts

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A bill has one row for all its payment reviews. When one failed transfer is
// recorded after all, only what the row says about that transfer goes.
func TestResolveCryptoSettlementReviewLeavesTheRest(t *testing.T) {
	ctx := context.Background()
	settled, later := "0x"+strings.Repeat("11", 32), "0x"+strings.Repeat("22", 32)
	db, business, _ := setupServiceTestDB(t)
	svc := NewService(db)
	next := uint(200)
	run := func(name string, do func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any))) {
		next++
		bill := database.Bill{ID: next, BusinessID: business.ID, BillNumber: "B", TotalAmount: 5000}
		t.Run(name, func(t *testing.T) {
			do(t, bill, func() (database.OperationalAlert, map[string]any) { return requireSingleBillReviewAlert(t, db, bill) })
		})
	}

	run("alone", func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any)) {
		require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
		require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, later))
		got, _ := alert()
		require.Equal(t, database.OperationalAlertStatusOpen, got.Status, "another transfer")
		require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, settled))
		got, _ = alert()
		require.Equal(t, database.OperationalAlertStatusResolved, got.Status)
		require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, settled))
	})
	run("before another one", func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any)) {
		require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
		require.NoError(t, svc.CreateCryptoAmountMismatchAlert(ctx, bill, later, nil))
		require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, settled))
		got, meta := alert()
		require.Equal(t, database.OperationalAlertStatusOpen, got.Status)
		require.Equal(t, "Crypto transfer with the wrong amount", got.Title)
		require.Equal(t, database.OperationalAlertPriorityHigh, got.Priority)
		require.Contains(t, got.Body, later)
		require.Equal(t, CryptoReviewReasonAmountMismatch, meta["reason"])
		require.Equal(t, later, meta["transaction_hash"])
		require.NotContains(t, string(got.Metadata), settled)
		// The row still merges later events of that transfer.
		require.NoError(t, svc.CreateCryptoAmountMismatchAlert(ctx, bill, later, nil))
		_, meta = alert()
		require.Empty(t, followUpTxHashes(t, meta))
	})
	run("after another one", func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any)) {
		require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, later, nil))
		require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
		require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, settled))
		got, meta := alert()
		require.Equal(t, database.OperationalAlertStatusOpen, got.Status)
		require.Equal(t, later, meta["transaction_hash"])
		require.Contains(t, got.Body, later)
		require.Empty(t, followUpTxHashes(t, meta))
	})
	run("beside a refund for a cancelled order", func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any)) {
		require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
		got, _ := alert()
		refund := "Cancelled order items are still on bill B. 1000¢ is owed without them, but 3000¢ is collected. Refund the guest 2000¢."
		require.NoError(t, db.Model(&got).Update("body", got.Body+" "+refund).Error)
		require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, settled))
		got, meta := alert()
		require.Equal(t, database.OperationalAlertStatusOpen, got.Status)
		require.Equal(t, refund, got.Body)
		require.NotEqual(t, "Verified crypto payment failed to settle", got.Title)
		require.Equal(t, "cancelled_order_refund", meta["reason"])
		require.EqualValues(t, 2000, meta["overpaid_cents"])
		require.NotContains(t, string(got.Metadata), settled)
	})
}
