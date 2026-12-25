package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
)

// setupSplitCapture is a 20.00 bill with one held share of 10.00 and an open
// Mercado Pago checkout for it under each of paymentIDs. The webhook reports
// the last one as captured.
func setupSplitCapture(t *testing.T, paymentIDs ...string) (*database.Bill, *testPaymentPlugin, *database.BillSplitShare) {
	t.Helper()
	bill, plugin := setupMercadoPagoCapture(t, paymentIDs[len(paymentIDs)-1])
	plugin.webhookResponse.Amount = 1000
	share := holdSplitShare(t, bill.ID, "guest-A", 1000)
	for _, id := range paymentIDs {
		require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
			BillID: bill.ID, ParticipantAddr: id, ParticipantName: pluginTrackerParticipantName("mercadopago", &share.ID),
			Amount: 1000, BillAmountCents: 1000, PaymentMethod: "mercadopago", Status: database.AltPaymentStatusPending,
			CreatedAt: time.Now().Add(-time.Hour),
		}).Error)
	}
	return bill, plugin, share
}

func splitTrackerStatus(t *testing.T, billID uint, paymentID string) database.AlternativePaymentStatus {
	t.Helper()
	var tracker database.AlternativePayment
	require.NoError(t, database.GetDB().Where("bill_id = ? AND participant_addr = ?", billID, paymentID).First(&tracker).Error)
	return tracker.Status
}

// One database error while closing the share must not take the guest's payment
// off the bill: the next delivery closes the share.
func TestSplitShareSettlementErrorKeepsThePayment(t *testing.T) {
	bill, plugin, share := setupSplitCapture(t, "701")
	failUpdates(t, "bill_split_shares", 1)

	require.Equal(t, http.StatusInternalServerError, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "701").Code)
	payment, err := database.GetPaymentByTxHash("plugin_701")
	require.NoError(t, err)
	require.Equal(t, database.PaymentStatusConfirmed, payment.Status)
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
	require.Equal(t, database.AltPaymentStatusPending, splitTrackerStatus(t, bill.ID, "701"), "the reconciliation sweep must still see it")
	open, err := loadPluginTrackersToReconcile(time.Now(), 50)
	require.NoError(t, err)
	require.Len(t, open, 1)

	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "701").Code)
	require.NoError(t, database.GetDB().First(share, share.ID).Error)
	require.Equal(t, database.BillSplitShareStatusSettled, share.Status)
	require.Equal(t, database.AltPaymentStatusConfirmed, splitTrackerStatus(t, bill.ID, "701"))
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
	require.Zero(t, plugin.refundCalls)
}

// A share that could not be looked up is not a payment without a share.
func TestSplitShareLookupErrorIsRetried(t *testing.T) {
	bill, _, share := setupSplitCapture(t, "702")
	restore := failNextQuery(t, "alternative_payments", "participant_name")
	require.Equal(t, http.StatusInternalServerError, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "702").Code)
	restore()

	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "702").Code)
	require.NoError(t, database.GetDB().First(share, share.ID).Error)
	require.Equal(t, database.BillSplitShareStatusSettled, share.Status)
}

// setupDoublePaidShare is setupSplitCapture with the share paid by 703. The
// webhook then reports a second payment for it, 704, which would fill the bill.
func setupDoublePaidShare(t *testing.T) (*database.Bill, *testPaymentPlugin) {
	t.Helper()
	bill, plugin, _ := setupSplitCapture(t, "703", "704")
	_, applied, err := NewPluginHandlers(nil, nil).updateBillPaymentStatus(bill.ID, "703", 1000, 0, "USD", "mercadopago", nil)
	require.NoError(t, err)
	require.True(t, applied)
	return bill, plugin
}

func receiptJobs(t *testing.T, billID uint) int64 {
	t.Helper()
	var count int64
	require.NoError(t, database.GetDB().Model(&database.PrintJob{}).Where("source_type = ? AND source_id = ?", "bill", billID).Count(&count).Error)
	return count
}

func fiscalJobs(t *testing.T, billID uint) int64 {
	t.Helper()
	var count int64
	require.NoError(t, database.GetDB().Model(&database.FiscalJob{}).Where("bill_id = ?", billID).Count(&count).Error)
	return count
}

// failStatement makes the nth SQL statement fail once. The returned func removes
// the fault and reports whether it was hit.
func failStatement(t *testing.T, nth int) func() bool {
	t.Helper()
	const name = "test:fail_statement"
	seen := 0
	fail := func(tx *gorm.DB) {
		if seen++; seen == nth {
			_ = tx.AddError(io.ErrUnexpectedEOF)
		}
	}
	callbacks := database.GetDB().Callback()
	require.NoError(t, callbacks.Query().Before("gorm:query").Register(name, fail))
	require.NoError(t, callbacks.Create().Before("gorm:create").Register(name, fail))
	require.NoError(t, callbacks.Update().Before("gorm:update").Register(name, fail))
	return func() bool {
		_ = callbacks.Query().Remove(name)
		_ = callbacks.Create().Remove(name)
		_ = callbacks.Update().Remove(name)
		return seen >= nth
	}
}

// Whichever statement fails, redeliveries end with the second payment off the
// bill and refunded, and the bill is never announced as paid.
func TestDoublePaidShareIsRefundedAfterAnyDatabaseError(t *testing.T) {
	const maxStatements = 200
	for n := 1; ; n++ {
		require.Less(t, n, maxStatements, "the fault is always hit")
		hit := false
		ok := t.Run(fmt.Sprint(n), func(t *testing.T) {
			bill, plugin := setupDoublePaidShare(t)
			remove := failStatement(t, n)
			codes := []int{postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code}
			hit = remove()
			for len(codes) < 4 && codes[len(codes)-1] != http.StatusOK {
				codes = append(codes, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code)
			}
			require.Equal(t, http.StatusOK, codes[len(codes)-1], "codes %v", codes)
			require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
			require.Equal(t, 1, plugin.refundCalls)
			require.Equal(t, "704", plugin.lastRefundPaymentID)
			require.Zero(t, plugin.lastRefundAmount, "a retry must send the same request")
			require.Zero(t, receiptJobs(t, bill.ID))
		})
		if !ok || !hit {
			require.Greater(t, n, 20, "the webhook runs more statements than this")
			return
		}
	}
}

// The provider refused the refund once. The next delivery refunds, and the alert
// stops asking staff for a manual refund.
func TestDoublePaidShareRefundIsRetriedAfterAProviderError(t *testing.T) {
	bill, plugin := setupDoublePaidShare(t)
	plugin.refundErr = errors.New("provider unavailable")
	require.Equal(t, http.StatusConflict, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code)
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
	require.Equal(t, database.AltPaymentStatusPending, splitTrackerStatus(t, bill.ID, "704"), "the reconciliation sweep must still see it")
	require.False(t, captureAutoRefundedOnAlert(t))

	plugin.refundErr = nil
	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code)
	require.Equal(t, 2, plugin.refundCalls)
	require.Zero(t, plugin.lastRefundAmount)
	require.True(t, captureAutoRefundedOnAlert(t))
	require.Equal(t, database.AltPaymentStatusFailed, splitTrackerStatus(t, bill.ID, "704"))

	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.created", "704").Code)
	require.Equal(t, 2, plugin.refundCalls, "refunded once is enough")
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
}

func captureAutoRefundedOnAlert(t *testing.T) bool {
	t.Helper()
	var alerts []database.OperationalAlert
	require.NoError(t, database.GetDB().Where("alert_type = ?", database.OperationalAlertTypePaymentRefundReview).Find(&alerts).Error)
	require.Len(t, alerts, 1)
	var metadata struct {
		AutoRefunded bool `json:"auto_refunded"`
	}
	require.NoError(t, json.Unmarshal(alerts[0].Metadata, &metadata))
	if metadata.AutoRefunded {
		require.Contains(t, alerts[0].Body, "do not refund it again")
	} else {
		require.Contains(t, alerts[0].Body, "the automatic refund failed")
	}
	return metadata.AutoRefunded
}

// The process stopped between taking the payment off the bill and refunding it,
// and the provider sends nothing more.
func TestReconciliationRefundsADoublePaymentLeftUnrefunded(t *testing.T) {
	bill, _ := setupDoublePaidShare(t)
	provider := registerReconcilingPlugin(t, "mercadopago")
	provider.responses["704"] = completedCapture("704", bill.ID, 1000)
	ph := NewPluginHandlers(nil, nil)
	_, _, err := ph.updateBillPaymentStatus(bill.ID, "704", 1000, 0, "USD", "mercadopago", nil)
	require.ErrorIs(t, err, errPluginSplitShareDoublePaid)

	for range 2 {
		ph.ReconcilePendingPluginPayments(context.Background(), 50)
		require.Equal(t, 1, provider.refundCalls)
		require.Equal(t, "704", provider.lastRefundPaymentID)
		require.Equal(t, database.AltPaymentStatusFailed, splitTrackerStatus(t, bill.ID, "704"))
		require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
	}
}

// The first refund went through but was not recorded, and the provider has
// forgotten its idempotency key. Asking staff to refund would pay the guest twice.
func TestRefusedRefundOfARefundedCaptureIsDone(t *testing.T) {
	bill, _ := setupDoublePaidShare(t)
	provider := registerReconcilingPlugin(t, "mercadopago")
	provider.verifySignature = true
	provider.webhookResponse = completedCapture("704", bill.ID, 1000)
	provider.refundErr = errors.New("already refunded")
	provider.responses["704"] = &plugins.WebhookResponse{PaymentID: "704", BillID: bill.ID, Status: "refunded", Success: true}

	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code)
	require.True(t, captureAutoRefundedOnAlert(t))
}

// A payment the provider reversed (refund or dispute) is not a double payment,
// even when somebody else has paid its share since.
func TestReplayOfProviderReversedSplitPaymentIsNotRefunded(t *testing.T) {
	bill, plugin := setupDoublePaidShare(t)
	require.NoError(t, database.ReversePluginPayment("plugin_703"))
	require.NoError(t, database.GetDB().Model(&database.BillSplitShare{}).Where("bill_id = ?", bill.ID).Update("payment_id", 9999).Error)
	plugin.webhookResponse = completedCapture("703", bill.ID, 1000)

	require.Equal(t, http.StatusConflict, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "703").Code)
	require.Zero(t, plugin.refundCalls)
	require.Zero(t, billPaidCents(t, bill.ID))
}

// 1.1.0 put a double payment on the bill before it noticed. The bill looks paid
// until the next delivery takes it off and refunds it, so no receipt or invoice
// may be queued before the rest is really paid.
func TestDoublePaymentAlreadyOnTheBillIsRefunded(t *testing.T) {
	bill, plugin := setupDoublePaidShare(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.BusinessFiscalSettings{}, &database.FiscalReceipt{}, &database.FiscalJob{}))
	seedPaymentRegressionFiscalSettings(t, bill.BusinessID)

	_, _, err := database.ApplyConfirmedPayment(database.ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "plugin", Amount: 1000,
		TxHash: "plugin_704", Status: database.PaymentStatusConfirmed, PaymentMethod: "mercadopago"}, nil)
	require.NoError(t, err)
	failUpdates(t, "bills", 1) // the one that takes the payment off
	require.Equal(t, http.StatusInternalServerError, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code)
	require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
	require.Zero(t, plugin.refundCalls)
	require.Zero(t, receiptJobs(t, bill.ID))
	require.Zero(t, fiscalJobs(t, bill.ID))

	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code)
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
	require.Equal(t, 1, plugin.refundCalls)
	require.Equal(t, "704", plugin.lastRefundPaymentID)
	require.Equal(t, database.AltPaymentStatusFailed, splitTrackerStatus(t, bill.ID, "704"))
	require.Zero(t, receiptJobs(t, bill.ID))
	require.Zero(t, fiscalJobs(t, bill.ID))

	_, applied, err := NewPluginHandlers(nil, nil).updateBillPaymentStatus(bill.ID, "705", 1000, 0, "USD", "mercadopago", nil)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, int64(1), receiptJobs(t, bill.ID))
	require.Equal(t, int64(1), fiscalJobs(t, bill.ID))
}

// A payment the provider has partly refunded since no longer equals its share.
// That is not a double payment, so a replay must not refund the rest.
func TestReplayOfPartlyRefundedSplitPaymentIsNotRefunded(t *testing.T) {
	bill, plugin, _ := setupSplitCapture(t, "705")
	failUpdates(t, "bill_split_shares", 1)
	require.Equal(t, http.StatusInternalServerError, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "705").Code)
	_, err := database.ApplyPluginRefundCumulative("plugin_705", 400)
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "705").Code)
	require.Zero(t, plugin.refundCalls)
	require.Equal(t, int64(600), billPaidCents(t, bill.ID))
}
