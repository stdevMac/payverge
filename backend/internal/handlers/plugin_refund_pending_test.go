package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
)

// interruptedRefundFixture is a bill paid in full by one Stripe payment of
// 100.00, with a provider double that also answers ReconcilePayment.
type interruptedRefundFixture struct {
	*capturePendingFixture
	provider *reconcilingTestPlugin
	payment  *database.Payment
}

func setupInterruptedRefund(t *testing.T) *interruptedRefundFixture {
	t.Helper()
	businessID := prepareProviderContractDatabase(t, "stripe", map[string]interface{}{"webhook_secret": capturePendingSecret})
	migrateSplitPluginTables(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.WebhookEvent{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	provider := registerReconcilingPlugin(t, "stripe")
	provider.verifySignature = true
	bill := newProviderContractBill(t, businessID, 10000)
	fx := &interruptedRefundFixture{
		capturePendingFixture: &capturePendingFixture{provider: "stripe", businessID: businessID, bill: bill, plugin: &provider.testPaymentPlugin},
		provider:              provider,
	}
	newReconcileTracker(t, bill.ID, "stripe", "pi_1", 10000, time.Minute)
	provider.webhookResponse = fx.captureResponse("pi_1")
	require.Equal(t, http.StatusOK, fx.deliver(t, "evt_capture").Code)
	fx.payment = fx.reload(t)
	require.Equal(t, database.PaymentStatusConfirmed, fx.payment.Status)
	return fx
}

func (fx *interruptedRefundFixture) deliver(t *testing.T, eventID string) *httptest.ResponseRecorder {
	t.Helper()
	return fx.send(t, eventID, fx.businessID, fx.bill.ID, time.Now())
}

func (fx *interruptedRefundFixture) refund() error {
	_, _, err := (&PaymentHandler{}).refundBillPaymentWithExternalTender(fx.bill, fx.payment.ID, "manager", "guest asked")
	return err
}

func (fx *interruptedRefundFixture) reload(t *testing.T) *database.Payment {
	t.Helper()
	payment, err := database.GetPaymentByTxHash("plugin_pi_1")
	require.NoError(t, err)
	return payment
}

// claim leaves the row as a refund that stopped `age` ago.
func (fx *interruptedRefundFixture) claim(t *testing.T, age time.Duration) {
	t.Helper()
	require.NoError(t, database.GetDB().Model(&database.Payment{}).Where("id = ?", fx.payment.ID).
		UpdateColumns(map[string]interface{}{"status": database.PaymentStatusRefundPending, "updated_at": time.Now().Add(-age)}).Error)
}

func (fx *interruptedRefundFixture) requireBooks(t *testing.T, status database.PaymentStatus, paid int64) {
	t.Helper()
	require.Equal(t, status, fx.reload(t).Status)
	require.Equal(t, paid, billPaidCents(t, fx.bill.ID))
}

func (fx *interruptedRefundFixture) alertReasons(t *testing.T) []string {
	t.Helper()
	var alerts []database.OperationalAlert
	require.NoError(t, database.GetDB().Where("alert_type = ?", database.OperationalAlertTypePaymentRefundReview).Find(&alerts).Error)
	reasons := []string{}
	for _, alert := range alerts {
		var metadata struct{ Reason string }
		require.NoError(t, json.Unmarshal(alert.Metadata, &metadata))
		reasons = append(reasons, metadata.Reason)
	}
	return reasons
}

// failUpdates makes the nth UPDATE of table fail once, like a dropped connection.
func failUpdates(t *testing.T, table string, nth int) {
	t.Helper()
	seen := 0
	name := "test:fail_" + table
	require.NoError(t, database.GetDB().Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table != table {
			return
		}
		if seen++; seen == nth {
			_ = tx.AddError(io.ErrUnexpectedEOF)
		}
	}))
	t.Cleanup(func() { _ = database.GetDB().Callback().Update().Remove(name) })
}

// The provider refunded, then the ledger write failed. A retry finishes the
// books without a second refund.
func TestInterruptedRefund_RetryFinishesTheBooks(t *testing.T) {
	fx := setupInterruptedRefund(t)
	failUpdates(t, "bills", 1)
	require.ErrorIs(t, fx.refund(), io.ErrUnexpectedEOF)
	require.Equal(t, 1, fx.provider.refundCalls)
	fx.requireBooks(t, database.PaymentStatusRefundPending, 10000)

	require.ErrorIs(t, fx.refund(), database.ErrPaymentNotRefundable, "the first attempt may still be running")
	require.Equal(t, 1, fx.provider.refundCalls)

	fx.claim(t, 10*time.Minute)
	fx.provider.responses["pi_1"] = &plugins.WebhookResponse{PaymentID: "pi_1", BillID: fx.bill.ID, Status: "refunded", Amount: 10000, Currency: "USD", Success: true}
	require.NoError(t, fx.refund())
	require.Equal(t, 1, fx.provider.refundCalls, "the provider already returned the money")
	fx.requireBooks(t, database.PaymentStatusRefunded, 0)
}

// The backend stopped before it called the provider: the retry makes the same
// refund, so the provider's idempotency key still matches.
func TestInterruptedRefund_RetrySendsARefundThatNeverLeft(t *testing.T) {
	fx := setupInterruptedRefund(t)
	fx.claim(t, 10*time.Minute)
	fx.provider.responses["pi_1"] = completedCapture("pi_1", fx.bill.ID, 10000)
	require.NoError(t, fx.refund())
	require.Equal(t, 1, fx.provider.refundCalls)
	require.Equal(t, int64(10000), fx.provider.lastRefundAmount)
	require.Equal(t, "pi_1", fx.provider.lastRefundPaymentID)
	fx.requireBooks(t, database.PaymentStatusRefunded, 0)
}

// Without a clear answer from the provider nothing is refunded and nothing is
// booked; staff get an alert that says what to check.
func TestInterruptedRefund_UnclearProviderAnswerRaisesAnAlert(t *testing.T) {
	partly := completedCapture("pi_1", 0, 10000)
	partly.RefundedCumulativeCents = int64Ptr(4000)
	for name, tc := range map[string]struct {
		answer *plugins.WebhookResponse
		err    error
	}{
		"unreachable":     {err: errors.New("timeout")},
		"pending":         {},
		"partly refunded": {answer: partly},
		"other bill":      {answer: completedCapture("pi_1", 987654, 10000)},
	} {
		t.Run(name, func(t *testing.T) {
			fx := setupInterruptedRefund(t)
			fx.claim(t, 10*time.Minute)
			fx.provider.err = tc.err
			fx.provider.responses["pi_1"] = tc.answer
			require.Error(t, fx.refund())
			require.Zero(t, fx.provider.refundCalls)
			fx.requireBooks(t, database.PaymentStatusRefundPending, 10000)
			require.Equal(t, []string{"refund_interrupted"}, fx.alertReasons(t))
		})
	}
}

// A provider notice that meets a refund in progress is asked for again, and is
// booked once that refund is known to be dead.
func TestProviderNoticeDuringRefundIsRetriedThenBooked(t *testing.T) {
	for name, tc := range map[string]struct {
		notice plugins.WebhookResponse
		status database.PaymentStatus
		paid   int64
	}{
		"full":                {plugins.WebhookResponse{Status: "refunded", Amount: 10000}, database.PaymentStatusReversed, 0},
		"partial":             {plugins.WebhookResponse{Status: "refunded", Amount: 4000}, database.PaymentStatusConfirmed, 6000},
		"cumulative":          {plugins.WebhookResponse{Status: "refunded", Amount: 10000, RefundedCumulativeCents: int64Ptr(10000)}, database.PaymentStatusRefunded, 0},
		"dispute":             {plugins.WebhookResponse{Status: "reversed", Amount: 4000, DisputedCents: int64Ptr(4000)}, database.PaymentStatusConfirmed, 6000},
		"completed, refunded": {plugins.WebhookResponse{Status: "completed", Amount: 10000, RefundedCumulativeCents: int64Ptr(4000)}, database.PaymentStatusConfirmed, 6000},
	} {
		t.Run(name, func(t *testing.T) {
			fx := setupInterruptedRefund(t)
			fx.claim(t, 0)
			notice := tc.notice
			notice.Success, notice.PaymentID, notice.BillID, notice.Currency = true, "pi_1", fx.bill.ID, "USD"
			fx.provider.webhookResponse = &notice

			require.Equal(t, http.StatusServiceUnavailable, fx.deliver(t, "evt_notice").Code)
			requireWebhookStatus(t, "plugin_stripe", "evt_notice", "failed")
			fx.requireBooks(t, database.PaymentStatusRefundPending, 10000)

			fx.claim(t, 10*time.Minute)
			require.Equal(t, http.StatusOK, fx.deliver(t, "evt_notice").Code)
			requireWebhookStatus(t, "plugin_stripe", "evt_notice", "processed")
			fx.requireBooks(t, tc.status, tc.paid)
			require.Equal(t, []string{"provider_change_recorded"}, fx.alertReasons(t))
		})
	}
}

// A replay of a refund total that is already booked says nothing about the
// refund in progress, so it must not end it.
func TestProviderNoticeAlreadyBookedLeavesTheRefundAlone(t *testing.T) {
	fx := setupInterruptedRefund(t)
	fx.provider.webhookResponse = &plugins.WebhookResponse{Success: true, Status: "refunded", PaymentID: "pi_1", BillID: fx.bill.ID, Amount: 10000, Currency: "USD", RefundedCumulativeCents: int64Ptr(3000)}
	require.Equal(t, http.StatusOK, fx.deliver(t, "evt_partial").Code)
	for _, age := range []time.Duration{0, 10 * time.Minute} {
		fx.claim(t, age)
		require.Equal(t, http.StatusOK, fx.deliver(t, "evt_partial_again_"+age.String()).Code)
		fx.requireBooks(t, database.PaymentStatusRefundPending, 7000)
	}
}

// The provider refunds and says so while its own HTTP answer times out. The
// notice is delivered again and corrects the books.
func TestRefundTimeoutDoesNotLoseTheProviderNotice(t *testing.T) {
	fx := setupInterruptedRefund(t)
	fx.provider.webhookResponse = &plugins.WebhookResponse{Success: true, Status: "refunded", PaymentID: "pi_1", BillID: fx.bill.ID, Amount: 10000, Currency: "USD"}
	fx.provider.refundErr = errors.New("context deadline exceeded")
	fx.provider.refundHook = func() {
		require.Equal(t, http.StatusServiceUnavailable, fx.deliver(t, "evt_refund").Code)
	}
	require.ErrorIs(t, fx.refund(), errPluginRefundFailed)
	fx.requireBooks(t, database.PaymentStatusConfirmed, 10000)

	require.Equal(t, http.StatusOK, fx.deliver(t, "evt_refund").Code)
	fx.requireBooks(t, database.PaymentStatusReversed, 0)
}

// A capture Payverge refunded itself is not income, even when the bill is open
// again by the time another "completed" event arrives.
func TestCompletedEventForAutoRefundedCaptureIsNotCredited(t *testing.T) {
	fx := setupInterruptedRefund(t)
	fx.provider.webhookResponse = fx.captureResponse("pi_2")
	require.Equal(t, http.StatusOK, fx.deliver(t, "evt_second").Code)
	require.Equal(t, 1, fx.provider.refundCalls)

	require.NoError(t, database.ReversePluginPayment("plugin_pi_1"))
	require.Equal(t, http.StatusOK, fx.deliver(t, "evt_second_again").Code)
	require.Equal(t, 1, fx.provider.refundCalls)
	require.Zero(t, billPaidCents(t, fx.bill.ID))
	_, err := database.GetPaymentByTxHash("plugin_pi_2")
	require.ErrorIs(t, err, database.ErrPaymentNotFound)

	bill, _, err := database.GetBillByIDLean(fx.bill.ID)
	require.NoError(t, err)
	outcome := NewPluginHandlers(nil, nil).settleReturnCapture(fx.provider, "stripe", bill, fx.provider.webhookResponse, 10000, 0, true, nil, "plugin_return")
	require.Equal(t, returnCaptureRefunded, outcome, "the guest return must not credit it either")
	require.Zero(t, billPaidCents(t, fx.bill.ID))
}

// failNextQuery makes the next SELECT of column from table fail. The returned
// function removes the fault.
func failNextQuery(t *testing.T, table, column string) func() {
	t.Helper()
	failed := false
	name := "test:fail_query_" + table
	require.NoError(t, database.GetDB().Callback().Query().Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if !failed && tx.Statement.Table == table && slices.Contains(tx.Statement.Selects, column) {
			failed = true
			_ = tx.AddError(io.ErrUnexpectedEOF)
		}
	}))
	return func() {
		require.True(t, failed, "the fault was never hit")
		_ = database.GetDB().Callback().Query().Remove(name)
	}
}

// Nobody retried: staff are told once per interrupted refund, not on every sweep.
func TestInterruptedRefundSweepAlertsOnce(t *testing.T) {
	fx := setupInterruptedRefund(t)
	sweep := func() int {
		n, err := AlertInterruptedPluginRefunds(context.Background(), time.Now())
		require.NoError(t, err)
		return n
	}
	fx.claim(t, time.Minute)
	require.Zero(t, sweep(), "still running")
	fx.claim(t, time.Hour)
	require.Equal(t, 1, sweep())
	require.Equal(t, []string{"refund_interrupted"}, fx.alertReasons(t))
	require.Zero(t, sweep())

	fx.provider.responses["pi_1"] = completedCapture("pi_1", fx.bill.ID, 10000)
	require.NoError(t, fx.refund())
	var open int64
	require.NoError(t, database.GetDB().Model(&database.OperationalAlert{}).
		Where("resource_type = ? AND status = ?", database.OperationalAlertResourceTypePayment, database.OperationalAlertStatusOpen).Count(&open).Error)
	require.Zero(t, open, "finishing the refund closes its alert")
}
