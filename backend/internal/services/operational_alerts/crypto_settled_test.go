package operational_alerts

import (
	"context"
	"fmt"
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
	require.NoError(t, db.AutoMigrate(&database.Bill{}, &database.Order{}, &database.DeliveryOrder{}))
	svc := NewService(db)
	next := uint(200)
	run := func(name string, do func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any))) {
		next++
		bill := database.Bill{ID: next, BusinessID: business.ID, BillNumber: name, TotalAmount: 1000, PaidAmount: 3000, TableID: next, Status: database.BillStatusPartial, Items: "[]"}
		t.Run(name, func(t *testing.T) {
			require.NoError(t, db.Create(&bill).Error)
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
		refund := refundRequest(bill, 2000)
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
	// A refund request was the headline until an urgent transfer took the row over.
	for name, left := range map[string]int64{"refund used up before the retry": 0, "refund partly used up before the retry": 500} {
		run(name, func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any)) {
			require.NoError(t, db.Create(&database.OperationalAlert{BusinessID: business.ID, AlertType: database.OperationalAlertTypePaymentRefundReview,
				ResourceType: database.OperationalAlertResourceTypeBill, ResourceID: int64(bill.ID), Status: database.OperationalAlertStatusOpen,
				Priority: database.OperationalAlertPriorityHigh, Title: "Cancelled order left the bill overpaid", Body: refundRequest(bill, 2000),
				Metadata: database.JSONRawMessage(`{"reason":"cancelled_order_refund","overpaid_cents":2000}`)}).Error)
			require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
			got, _ := alert()
			require.Equal(t, "Verified crypto payment failed to settle", got.Title)
			// An order that waited is accepted, and the transfer is recorded.
			require.NoError(t, db.Model(&bill).Update("total_amount", bill.PaidAmount-left).Error)
			require.NoError(t, svc.ResolveCryptoSettlementReview(ctx, bill, settled))
			got, meta := alert()
			if left == 0 {
				require.Equal(t, database.OperationalAlertStatusResolved, got.Status)
				return
			}
			require.Equal(t, database.OperationalAlertStatusOpen, got.Status)
			require.Equal(t, "Cancelled order left the bill overpaid", got.Title)
			require.Equal(t, refundRequest(bill, left), got.Body)
			require.EqualValues(t, left, meta["overpaid_cents"])
			require.Empty(t, followUpTxHashes(t, meta))
		})
	}
	run("the same transfer is refused again", func(t *testing.T, bill database.Bill, alert func() (database.OperationalAlert, map[string]any)) {
		require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
		first, _ := alert()
		body := first.Body + " " + refundRequest(bill, 2000)
		require.NoError(t, db.Model(&first).Update("body", body).Error)
		for range 2 {
			require.NoError(t, svc.CreateCryptoSettlementReviewAlert(ctx, bill, settled, nil))
			got, _ := alert()
			require.Equal(t, body, got.Body)
		}
	})
}

// refundRequest is what settling the bill writes when due is collected too much.
func refundRequest(bill database.Bill, due int64) string {
	return fmt.Sprintf("Cancelled order items were taken off bill %s. %d¢ is owed without them, but %d¢ is collected. Refund the guest %d¢.",
		bill.Label(), bill.PaidAmount-due, bill.PaidAmount, due)
}
