package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
)

// onPaymentLookup runs hook after every read of the payments table, numbered
// from 1, so a test can change the ledger between two reads of one request.
func onPaymentLookup(t *testing.T, hook func(tx *gorm.DB, n int)) {
	t.Helper()
	const name = "test:payment_lookup"
	lookups := 0
	queries := database.GetDB().Callback().Query()
	require.NoError(t, queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table != "payments" {
			return
		}
		lookups++
		hook(tx, lookups)
	}))
	t.Cleanup(func() { _ = queries.Remove(name) })
}

func postMercadoPagoCapture(businessID, billID uint, action, paymentID string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/?bill_id=%d&business_id=%d", billID, businessID),
		bytes.NewBufferString(fmt.Sprintf(`{"action":%q,"data":{"id":%q}}`, action, paymentID)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("x-signature", "ts=1,v1=stub")
	NewPluginHandlers(nil, nil).handlePaymentWebhook(c, "mercadopago")
	return w
}

func setupMercadoPagoCapture(t *testing.T, paymentID string) (*database.Bill, *testPaymentPlugin) {
	t.Helper()
	setupReconcileTest(t)
	bill := newReconcileBill(t, 2000)
	enableTestMercadoPagoPlugin(t, bill.BusinessID)
	plugin := &testPaymentPlugin{name: "mercadopago", verifySignature: true, webhookResponse: completedCapture(paymentID, bill.ID, 2000)}
	plugins.GlobalRegistry.RegisterPlugin(plugin)
	return bill, plugin
}

// payment.created and payment.updated for one payment are separate events and can
// run at once. The one that finds the bill already paid by the other must not
// refund the payment that paid it.
func TestPairedWebhookDoesNotRefundTheCaptureThatPaidTheBill(t *testing.T) {
	for name, ledgerDown := range map[string]bool{"ledger readable": false, "ledger lookup fails": true} {
		t.Run(name, func(t *testing.T) {
			bill, plugin := setupMercadoPagoCapture(t, "555")
			onPaymentLookup(t, func(tx *gorm.DB, n int) {
				switch {
				case n == 1:
					// The first lookup found nothing; the other delivery commits now.
					db := database.GetDB()
					require.NoError(t, db.Create(&database.Payment{
						BillID: bill.ID, PayerAddr: "plugin", Amount: 2000, TxHash: "plugin_555",
						Status: database.PaymentStatusConfirmed, PaymentMethod: "mercadopago",
					}).Error)
					require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", bill.ID).
						Updates(map[string]any{"paid_amount": 2000, "status": database.BillStatusPaid}).Error)
				case n == 2 && ledgerDown:
					_ = tx.AddError(errors.New("database unavailable"))
				}
			})

			w := postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.created", "555")

			require.Zero(t, plugin.refundCalls)
			require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
			require.Equal(t, int64(1), billPaymentCount(t, bill.ID))
			if ledgerDown {
				require.GreaterOrEqual(t, w.Code, 400, "the provider must retry")
			} else {
				require.Equal(t, http.StatusOK, w.Code)
			}
		})
	}
}

// A partial refund carried by the losing delivery still reaches the ledger.
func TestAlreadySettledCaptureStillAppliesProviderRefund(t *testing.T) {
	bill, plugin := setupMercadoPagoCapture(t, "556")
	require.NoError(t, database.GetDB().Create(&database.Payment{
		BillID: bill.ID, PayerAddr: "plugin", Amount: 2000, TxHash: "plugin_556",
		Status: database.PaymentStatusConfirmed, PaymentMethod: "mercadopago",
	}).Error)
	require.NoError(t, database.GetDB().Model(bill).Updates(map[string]any{"paid_amount": 2000, "status": database.BillStatusPaid}).Error)
	refunded := int64(500)
	plugin.webhookResponse.RefundedCumulativeCents = &refunded
	plugin.webhookResponse.Currency = "EUR" // the business currency changed since

	w := postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "556")

	require.Equal(t, http.StatusOK, w.Code)
	require.Zero(t, plugin.refundCalls)
	require.Equal(t, int64(1500), billPaidCents(t, bill.ID))
}

// A capture of a different payment on a paid bill is still returned.
func TestOtherCaptureOnPaidBillIsStillRefunded(t *testing.T) {
	bill, plugin := setupMercadoPagoCapture(t, "557")
	require.NoError(t, database.GetDB().Model(bill).Updates(map[string]any{"paid_amount": 2000, "status": database.BillStatusPaid}).Error)

	w := postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "557")

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 1, plugin.refundCalls)
}

// A second capture for a split share that is already paid is in the ledger too,
// but only as an applied and reversed row, so it must still be refunded.
func TestWebhookRefundsDoublePaidSplitShare(t *testing.T) {
	bill, plugin := setupMercadoPagoCapture(t, "559")
	plugin.webhookResponse.Amount = 1000
	share := holdSplitShare(t, bill.ID, "guest-A", 1000)
	for _, id := range []string{"558", "559"} {
		require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
			BillID: bill.ID, ParticipantAddr: id, ParticipantName: pluginTrackerParticipantName("mercadopago", &share.ID),
			Amount: 1000, BillAmountCents: 1000, PaymentMethod: "mercadopago", Status: database.AltPaymentStatusPending,
		}).Error)
	}
	_, applied, err := NewPluginHandlers(nil, nil).updateBillPaymentStatus(bill.ID, "558", 1000, 0, "USD", "mercadopago", nil)
	require.NoError(t, err)
	require.True(t, applied)

	w := postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "559")

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 1, plugin.refundCalls)
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
}

// The Orders API may leave the currency out. That is not a mismatch; a named
// other currency is, and so is a missing one on any other kind of payment.
func TestMercadoPagoOrderWithoutCurrencySettles(t *testing.T) {
	for _, tc := range []struct {
		name, paymentID, currency string
		settles                   bool
	}{
		{"order without currency", "ORD01ABC", "", true},
		{"order in another currency", "ORD01ABC", "ARS", false},
		{"payment without currency", "777", "", false},
	} {
		requireOutcome := func(t *testing.T, bill *database.Bill, refunds int) {
			t.Helper()
			if tc.settles {
				require.Zero(t, refunds)
				require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
				return
			}
			require.Equal(t, 1, refunds)
			require.Zero(t, billPaidCents(t, bill.ID))
		}
		t.Run("sweep: "+tc.name, func(t *testing.T) {
			ph := setupReconcileTest(t)
			bill := newReconcileBill(t, 2000)
			newReconcileTracker(t, bill.ID, "mercadopago", tc.paymentID, 2000, time.Hour)
			plugin := registerReconcilingPlugin(t, "mercadopago")
			response := completedCapture(tc.paymentID, bill.ID, 2000)
			response.Currency = tc.currency
			plugin.responses[tc.paymentID] = response
			ph.ReconcilePendingPluginPayments(context.Background(), 50)
			requireOutcome(t, bill, plugin.refundCalls)
		})
		t.Run("webhook: "+tc.name, func(t *testing.T) {
			bill, plugin := setupMercadoPagoCapture(t, tc.paymentID)
			plugin.webhookResponse.Currency = tc.currency
			w := postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", tc.paymentID)
			require.Equal(t, http.StatusOK, w.Code)
			requireOutcome(t, bill, plugin.refundCalls)
		})
	}
}

// A declined capture spends the PayPal order, so the guest must be able to start
// a new checkout for the same share at once.
func TestPayPalReturnDeclinedCaptureFreesTheRetry(t *testing.T) {
	fx := setupReturnFixture(t, "paypal", database.BillStatusOpen, "ORDER-DECLINED", "capture-declined", "USD")
	migrateSplitPluginTables(t)
	holdUntil := time.Now().Add(10 * time.Minute)
	share := &database.BillSplitShare{
		BillID: fx.bill.ID, GuestSessionID: "guest", Mode: database.BillSplitModeCustom,
		AmountCents: 2500, Status: database.BillSplitShareStatusHeld, HoldExpiresAt: &holdUntil,
	}
	require.NoError(t, database.GetDB().Create(share).Error)
	require.NoError(t, database.GetDB().Model(&database.AlternativePayment{}).
		Where("participant_addr = ?", "ORDER-DECLINED").
		Update("participant_name", pluginTrackerParticipantName("paypal", &share.ID)).Error)
	returnFromPayPal := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet,
			fmt.Sprintf("/paypal/return?bill_id=%d&token=ORDER-DECLINED&PayerID=payer-1", fx.bill.ID), nil)
		NewPluginHandlers(nil, nil).HandlePayPalReturn(c)
		return w
	}
	retryState := func() (int, bool) {
		attempt, err := pluginCheckoutAttempt(fx.bill.ID, "paypal", time.Now())
		require.NoError(t, err)
		held, err := hasPendingPluginTrackerForSplitShare(fx.bill.ID, share.ID)
		require.NoError(t, err)
		return attempt, held
	}

	fx.plugin.returnResponse.Status = "pending"
	returnFromPayPal()
	attempt, held := retryState()
	require.Equal(t, 0, attempt, "a capture under review keeps its order")
	require.True(t, held)

	fx.plugin.returnResponse.Status = "failed"
	requireFailedReturnRedirect(t, returnFromPayPal())
	attempt, held = retryState()
	require.Equal(t, 1, attempt, "the retry must not replay the spent order")
	require.False(t, held, "the share must be free for the retry")
	require.Zero(t, fx.plugin.refundCalls)
	requireNoLedgerRow(t, fx.bill.ID)
}
