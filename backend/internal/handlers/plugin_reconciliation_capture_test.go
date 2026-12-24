package handlers

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
)

// reconcilingTestPlugin is a payment plugin that answers ReconcilePayment, like
// the built-in providers do.
type reconcilingTestPlugin struct {
	testPaymentPlugin
	responses map[string]*plugins.WebhookResponse
	err       error
	asked     []string
	captured  []string
	capture   *plugins.WebhookResponse
}

func (p *reconcilingTestPlugin) ReconcilePayment(_ uint, _ uint, trackerID string) (*plugins.WebhookResponse, error) {
	p.asked = append(p.asked, trackerID)
	if p.err != nil {
		return nil, p.err
	}
	if response := p.responses[trackerID]; response != nil {
		copied := *response
		return &copied, nil
	}
	return &plugins.WebhookResponse{PaymentID: trackerID, Status: "pending", Success: true}, nil
}

func (p *reconcilingTestPlugin) CapturePaymentReturn(_ uint, _ uint, orderID string) (*plugins.WebhookResponse, error) {
	p.captured = append(p.captured, orderID)
	return p.capture, nil
}

func registerReconcilingPlugin(t *testing.T, name string) *reconcilingTestPlugin {
	t.Helper()
	plugin := &reconcilingTestPlugin{
		testPaymentPlugin: testPaymentPlugin{name: name},
		responses:         map[string]*plugins.WebhookResponse{},
	}
	plugins.GlobalRegistry.RegisterPlugin(plugin)
	t.Cleanup(func() { plugins.GlobalRegistry.UnregisterPlugin(name) })
	return plugin
}

func completedCapture(captureID string, billID uint, cents int64) *plugins.WebhookResponse {
	return &plugins.WebhookResponse{PaymentID: captureID, BillID: billID, Status: "completed", Amount: cents, Currency: "USD", Success: true}
}

func newReconcileBill(t *testing.T, total int64) *database.Bill {
	t.Helper()
	business := createTestBusiness(t)
	require.NoError(t, database.GetDB().Model(business).Update("default_currency", "USD").Error)
	bill := &database.Bill{
		BusinessID: business.ID, BillNumber: fmt.Sprintf("B-recon-%d", time.Now().UnixNano()),
		Status: database.BillStatusOpen, Items: "[]", Subtotal: total, TotalAmount: total,
	}
	require.NoError(t, database.GetDB().Create(bill).Error)
	return bill
}

func newReconcileTracker(t *testing.T, billID uint, method, trackerID string, cents int64, age time.Duration) *database.AlternativePayment {
	t.Helper()
	at := time.Now().Add(-age)
	tracker := &database.AlternativePayment{
		BillID: billID, ParticipantAddr: trackerID, ParticipantName: method, Amount: cents, BillAmountCents: cents,
		PaymentMethod: database.AlternativePaymentMethod(method), Status: database.AltPaymentStatusPending,
		CreatedAt: at, UpdatedAt: at,
	}
	require.NoError(t, database.GetDB().Create(tracker).Error)
	return tracker
}

func reloadTracker(t *testing.T, id uint) database.AlternativePayment {
	t.Helper()
	var tracker database.AlternativePayment
	require.NoError(t, database.GetDB().First(&tracker, id).Error)
	return tracker
}

func billPaidCents(t *testing.T, id uint) int64 {
	t.Helper()
	bill, _, err := database.GetBillByIDLean(id)
	require.NoError(t, err)
	return bill.PaidAmount
}

func billPaymentCount(t *testing.T, billID uint) int64 {
	t.Helper()
	var count int64
	require.NoError(t, database.GetDB().Model(&database.Payment{}).Where("bill_id = ?", billID).Count(&count).Error)
	return count
}

func setupReconcileTest(t *testing.T) *PluginHandlers {
	t.Helper()
	setupHandlerTestDB(t)
	migrateSplitPluginTables(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.WebhookEvent{}))
	return &PluginHandlers{}
}

// An approved PayPal order holds no money: it must be captured, never credited.
func TestReconcileApprovedOrderIsCapturedNotCredited(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 2000)
	tracker := newReconcileTracker(t, bill.ID, "paypal", "ORDER-1", 2000, time.Hour)
	plugin := registerReconcilingPlugin(t, "paypal")
	plugin.responses["ORDER-1"] = &plugins.WebhookResponse{PaymentID: "ORDER-1", Status: "approved", Success: true}
	plugin.capture = &plugins.WebhookResponse{PaymentID: "CAPTURE-1", BillID: bill.ID, Status: "pending", Success: true}

	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, []string{"ORDER-1"}, plugin.captured)
	require.Zero(t, billPaidCents(t, bill.ID), "a pending capture is not received money")
	require.Equal(t, database.AltPaymentStatusPending, reloadTracker(t, tracker.ID).Status)

	plugin.capture = completedCapture("CAPTURE-1", bill.ID, 2000)
	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
	_, err := database.GetPaymentByTxHash("plugin_CAPTURE-1")
	require.NoError(t, err)
}

// The generic fallback has no way to capture, so "approved" stays open there.
func TestReconcileFallbackDoesNotSettleApproved(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 2000)
	newReconcileTracker(t, bill.ID, "recon-approved", "ORDER-1", 2000, time.Hour)
	registerReconPlugin(t, "recon-approved", "APPROVED")

	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Zero(t, billPaidCents(t, bill.ID))
}

func TestReconcileNeverCapturesWhatTheBillCannotTake(t *testing.T) {
	for name, prepare := range map[string]func(*testing.T, *database.Bill, *database.AlternativePayment){
		"bill closed": func(t *testing.T, bill *database.Bill, _ *database.AlternativePayment) {
			require.NoError(t, database.GetDB().Model(bill).Update("status", database.BillStatusClosed).Error)
		},
		"already mostly paid": func(t *testing.T, bill *database.Bill, _ *database.AlternativePayment) {
			require.NoError(t, database.GetDB().Model(bill).Updates(map[string]any{"paid_amount": 500, "status": database.BillStatusPartial}).Error)
		},
		"share settled": func(t *testing.T, bill *database.Bill, tracker *database.AlternativePayment) {
			share := &database.BillSplitShare{BillID: bill.ID, GuestSessionID: "g", Mode: "equal", AmountCents: 2000, Status: database.BillSplitShareStatusSettled}
			require.NoError(t, database.GetDB().Create(share).Error)
			require.NoError(t, database.GetDB().Model(tracker).Update("participant_name", pluginTrackerParticipantName("paypal", &share.ID)).Error)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ph := setupReconcileTest(t)
			bill := newReconcileBill(t, 2000)
			tracker := newReconcileTracker(t, bill.ID, "paypal", "ORDER-1", 2000, time.Hour)
			prepare(t, bill, tracker)
			plugin := registerReconcilingPlugin(t, "paypal")
			plugin.responses["ORDER-1"] = &plugins.WebhookResponse{PaymentID: "ORDER-1", Status: "approved", Success: true}

			ph.ReconcilePendingPluginPayments(context.Background(), 50)
			require.Empty(t, plugin.captured)
			require.Equal(t, database.AltPaymentStatusFailed, reloadTracker(t, tracker.ID).Status)
		})
	}
}

// The sweep must record the capture under the id its webhook and refunds use.
func TestReconcileSettlesUnderCaptureIDSoLateWebhookIsIdempotent(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	tracker := newReconcileTracker(t, bill.ID, "stripe", "cs_1", 2000, time.Hour)
	plugin := registerReconcilingPlugin(t, "stripe")
	plugin.responses["cs_1"] = completedCapture("pi_1", bill.ID, 2000)

	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
	row := reloadTracker(t, tracker.ID)
	require.Equal(t, database.AltPaymentStatusConfirmed, row.Status)
	require.Equal(t, "pi_1", row.ParticipantAddr)
	require.True(t, pluginTrackerNameHasProviderTrackerID(row.ParticipantName, "cs_1"))

	// What the webhook does for the same capture.
	require.NoError(t, rekeyTrackedPluginPayment(bill.ID, "cs_1", "pi_1"))
	_, applied, err := ph.updateBillPaymentStatus(bill.ID, "pi_1", 2000, 0, "USD", "stripe", nil)
	require.NoError(t, err)
	require.False(t, applied)
	require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
	require.Equal(t, int64(1), billPaymentCount(t, bill.ID))
}

// Rows an earlier release settled under the checkout id are repaired when the
// webhook arrives, instead of being credited a second time.
func TestRekeyMovesPaymentRecordedUnderCheckoutID(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	newReconcileTracker(t, bill.ID, "paypal", "ORDER-1", 2000, time.Hour)
	_, applied, err := ph.updateBillPaymentStatus(bill.ID, "ORDER-1", 2000, 0, "USD", "paypal", nil)
	require.NoError(t, err)
	require.True(t, applied)

	require.NoError(t, rekeyTrackedPluginPayment(bill.ID, "ORDER-1", "CAPTURE-1"))
	_, applied, err = ph.updateBillPaymentStatus(bill.ID, "CAPTURE-1", 2000, 0, "USD", "paypal", nil)
	require.NoError(t, err)
	require.False(t, applied)
	require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
	require.Equal(t, int64(1), billPaymentCount(t, bill.ID))
	_, err = database.GetPaymentByTxHash("plugin_CAPTURE-1")
	require.NoError(t, err, "refunds need the capture id")
}

// The provider's amount decides, not the tracker's.
func TestReconcileRefundsCaptureThatCannotSettle(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	tracker := newReconcileTracker(t, bill.ID, "stripe", "cs_1", 2000, time.Hour)
	plugin := registerReconcilingPlugin(t, "stripe")
	plugin.responses["cs_1"] = completedCapture("pi_1", bill.ID, 1500)

	plugin.refundErr = errors.New("provider down")
	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, 1, plugin.refundCalls)
	require.Equal(t, database.AltPaymentStatusPending, reloadTracker(t, tracker.ID).Status, "retry the refund later")

	plugin.refundErr = nil
	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, "pi_1", plugin.lastRefundPaymentID)
	require.Equal(t, 2, plugin.refundCalls)
	require.Equal(t, []string{"cs_1", "pi_1", "cs_1"}, plugin.asked,
		"each sweep asks by checkout id; the refused refund asks whether the capture is already refunded")
	require.Zero(t, billPaidCents(t, bill.ID))
	require.Equal(t, database.AltPaymentStatusFailed, reloadTracker(t, tracker.ID).Status)

	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, 2, plugin.refundCalls)
}

func TestReconcileSkipsCaptureAlreadyAutoRefunded(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 2000)
	tracker := newReconcileTracker(t, bill.ID, "stripe", "cs_1", 2000, time.Hour)
	plugin := registerReconcilingPlugin(t, "stripe")
	plugin.responses["cs_1"] = completedCapture("pi_1", bill.ID, 2000)
	recordPluginCaptureAutoRefunded("stripe", "pi_1")

	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Zero(t, billPaidCents(t, bill.ID))
	require.Zero(t, plugin.refundCalls)
	require.Equal(t, database.AltPaymentStatusFailed, reloadTracker(t, tracker.ID).Status)
}

func TestReconcileAppliesProviderPartialRefund(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	newReconcileTracker(t, bill.ID, "stripe", "cs_1", 2000, time.Hour)
	plugin := registerReconcilingPlugin(t, "stripe")
	response := completedCapture("pi_1", bill.ID, 2000)
	refunded := int64(500)
	response.RefundedCumulativeCents = &refunded
	plugin.responses["cs_1"] = response

	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, int64(1500), billPaidCents(t, bill.ID))
}

// Abandoned checkouts and manual tenders used to fill every batch, so a real
// stranded payment behind them was never looked at.
func TestReconcileBacklogDoesNotStarveStrandedPayments(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	for i := 0; i < 12; i++ {
		newReconcileTracker(t, bill.ID, "cash", fmt.Sprintf("cash-%d", i), 100, 72*time.Hour)
		newReconcileTracker(t, bill.ID, "stripe", fmt.Sprintf("cs_open_%d", i), 100, 48*time.Hour)
	}
	newReconcileTracker(t, bill.ID, "stripe", "cs_paid", 2000, time.Hour)

	expiredAt := time.Now().Add(-2 * time.Hour)
	order := newReconcileTracker(t, bill.ID, "mercadopago", "ORDEXPIRED", 700, 26*time.Hour)
	require.NoError(t, database.GetDB().Model(order).Updates(map[string]any{
		"status": database.AltPaymentStatusExpired, "expires_at": &expiredAt,
	}).Error)

	stripe := registerReconcilingPlugin(t, "stripe")
	stripe.responses["cs_paid"] = completedCapture("pi_paid", bill.ID, 2000)
	mercadopago := registerReconcilingPlugin(t, "mercadopago")
	mercadopago.responses["ORDEXPIRED"] = completedCapture("ORDEXPIRED", bill.ID, 700)

	ph.ReconcilePendingPluginPayments(context.Background(), 5)
	require.Equal(t, int64(700), billPaidCents(t, bill.ID), "expired orders keep their share of the batch")
	for i := 0; i < 3; i++ {
		ph.ReconcilePendingPluginPayments(context.Background(), 5)
	}
	require.Equal(t, int64(2700), billPaidCents(t, bill.ID))
}

func TestReconcileClosesAbandonedCheckoutsButNotOnProviderErrors(t *testing.T) {
	ph := setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	old := newReconcileTracker(t, bill.ID, "paypal", "ORDER-OLD", 100, 31*24*time.Hour)
	recent := newReconcileTracker(t, bill.ID, "paypal", "ORDER-RECENT", 100, 20*24*time.Hour)
	plugin := registerReconcilingPlugin(t, "paypal")

	plugin.err = errors.New("provider down")
	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, database.AltPaymentStatusPending, reloadTracker(t, old.ID).Status)

	plugin.err = nil
	ph.ReconcilePendingPluginPayments(context.Background(), 50)
	require.Equal(t, database.AltPaymentStatusExpired, reloadTracker(t, old.ID).Status)
	require.Equal(t, database.AltPaymentStatusPending, reloadTracker(t, recent.ID).Status)
}

func TestPluginCheckoutAttemptOnlyAdvancesPastFinishedCheckouts(t *testing.T) {
	setupReconcileTest(t)
	bill := newReconcileBill(t, 5000)
	now := time.Now()
	attempt := func() int {
		n, err := pluginCheckoutAttempt(bill.ID, "stripe", now)
		require.NoError(t, err)
		return n
	}
	require.Equal(t, 0, attempt())
	open := newReconcileTracker(t, bill.ID, "stripe", "cs_1", 1000, time.Minute)
	require.Equal(t, 0, attempt(), "a double tap replays the open checkout")
	require.NoError(t, database.GetDB().Model(open).Update("status", database.AltPaymentStatusConfirmed).Error)
	require.Equal(t, 1, attempt(), "a second equal payment gets its own checkout")
	newReconcileTracker(t, bill.ID, "stripe", "cs_2", 1000, 4*time.Hour)
	require.Equal(t, 2, attempt(), "a stale checkout link is not replayed")
	newReconcileTracker(t, bill.ID, "paypal", "ORDER", 1000, 4*time.Hour)
	require.Equal(t, 2, attempt())
}
