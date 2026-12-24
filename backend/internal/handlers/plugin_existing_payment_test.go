package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
	"github.com/stdevmac/payverge/backend/internal/plugins/mercadopago"
	"github.com/stdevmac/payverge/backend/internal/plugins/stripe"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func turnPluginOff(t *testing.T, businessID uint) {
	t.Helper()
	require.NoError(t, database.GetDB().Model(&database.BusinessPlugin{}).
		Where("business_id = ?", businessID).Update("is_enabled", false).Error)
}

func setupManualStripe(t *testing.T, secret string) (uint, *database.Bill) {
	t.Helper()
	config := map[string]interface{}{"secret_key": "sk_live_manual_123456", "publishable_key": "pk_live_manual_123456"}
	if secret != "" {
		config["webhook_secret"] = secret
	}
	businessID := prepareProviderContractDatabase(t, "stripe", config)
	plugins.GlobalRegistry.RegisterPlugin(stripe.NewStripePlugin(services.NewPluginService(database.GetDBWrapper())))
	t.Cleanup(func() { plugins.GlobalRegistry.UnregisterPlugin("stripe") })
	return businessID, newProviderContractBill(t, businessID, 10000)
}

func sendManualStripe(t *testing.T, event map[string]interface{}, secret string) *httptest.ResponseRecorder {
	t.Helper()
	event["object"] = "event"
	if _, ok := event["created"]; !ok {
		event["created"] = time.Now().Unix()
	}
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(payload))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Stripe-Signature", signStripePayload(t, payload, secret))
	NewPluginHandlers(nil, nil).handlePaymentWebhook(c, "stripe")
	return w
}

func webhookRowCount(t *testing.T) int64 {
	t.Helper()
	var count int64
	require.NoError(t, database.GetDB().Model(&database.WebhookEvent{}).Count(&count).Error)
	return count
}

// A venue with its own Stripe keys gets disputes without an account and without
// metadata. The disputed payment says whose they are.
func TestManualStripeDispute_ResolvedFromTheRecordedPayment(t *testing.T) {
	const secret = "whsec_manual_dispute"
	businessID, bill := setupManualStripe(t, secret)
	const pi = "pi_manual_dispute"

	dispute := func(id string, created time.Time) map[string]interface{} {
		return stripeDisputeEvent(id, "charge.dispute.funds_withdrawn", pi, 4000, created)
	}

	// Before the payment is recorded nobody can be asked for a secret: retry.
	early := sendManualStripe(t, dispute("evt_d", time.Now()), secret)
	require.Equal(t, http.StatusServiceUnavailable, early.Code, early.Body.String())
	require.NotEmpty(t, early.Header().Get("Retry-After"))
	require.Zero(t, webhookRowCount(t), "an unverified event leaves no row")

	w := sendManualStripe(t, stripeCheckoutCompletedEvent("evt_capture", pi, bill.ID, businessID, 10000), secret)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireBillPaid(t, bill.ID, 10000)

	// A wrong signature is answered like an unknown payment and changes nothing.
	forged := sendManualStripe(t, dispute("evt_d", time.Now()), "whsec_forged")
	require.Equal(t, early.Code, forged.Code)
	require.Equal(t, early.Body.String(), forged.Body.String())
	requireBillPaid(t, bill.ID, 10000)

	w = sendManualStripe(t, dispute("evt_d", time.Now()), secret)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireBillPaid(t, bill.ID, 6000)
	require.EqualValues(t, 1, countRefundReviewAlerts(t, businessID))

	// An old dispute of an unknown payment stops being retried.
	stale := stripeDisputeEvent("evt_stale", "charge.dispute.created", "pi_unknown", 4000, time.Now().Add(-pluginCapturePendingMaxAge-time.Hour))
	w = sendManualStripe(t, stale, secret)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestStripeWebhookAfterStripeIsTurnedOff(t *testing.T) {
	t.Run("own keys", func(t *testing.T) {
		const secret = "whsec_manual_off"
		businessID, bill := setupManualStripe(t, secret)
		turnPluginOff(t, businessID)
		w := sendManualStripe(t, stripeCheckoutCompletedEvent("evt_late", "pi_late", bill.ID, businessID, 10000), secret)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		requireBillPaid(t, bill.ID, 10000)
		w = sendManualStripe(t, stripeCheckoutCompletedEvent("evt_forged", "pi_forged", bill.ID, businessID, 10000), "whsec_forged")
		require.NotEqual(t, http.StatusOK, w.Code)
	})
	t.Run("connect", func(t *testing.T) {
		fx := setupStripeConnectDisputeFixture(t)
		w := fx.send(t, stripeCheckoutCompletedEvent("evt_c", "pi_c", fx.bill.ID, fx.businessID, 10000))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		turnPluginOff(t, fx.businessID)
		w = fx.send(t, stripeDisputeEvent("evt_d", "charge.dispute.funds_withdrawn", "pi_c", 4000, time.Now()))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		requireBillPaid(t, fx.bill.ID, 6000)
	})
}

// A venue that turned Stripe off never makes the account ambiguous for the one
// that has it on, except for a dispute, which belongs to whoever took the payment.
func TestStripeConnectTenant_TurnedOffVenueSharesTheAccount(t *testing.T) {
	fx := setupStripeConnectDisputeFixture(t)
	other := createTestBusinessWithName(t, "Second venue")
	var plugin database.Plugin
	require.NoError(t, database.GetDB().Where("name = ?", "stripe").First(&plugin).Error)
	require.NoError(t, database.EnableBusinessPlugin(other.ID, plugin.ID, map[string]interface{}{
		"connection_mode": "oauth", "stripe_user_id": fx.account, "oauth_status": "connected", "live_mode": true,
	}))
	w := fx.send(t, stripeCheckoutCompletedEvent("evt_c", "pi_c", fx.bill.ID, fx.businessID, 10000))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	turnPluginOff(t, fx.businessID)

	tenant, err := resolveStripeWebhookTenant(map[string]interface{}{"account": fx.account, "type": "charge.refunded"})
	require.NoError(t, err)
	require.False(t, tenant.ambiguous)
	require.Equal(t, other.ID, tenant.businessID)

	w = fx.send(t, stripeDisputeEvent("evt_d", "charge.dispute.funds_withdrawn", "pi_c", 4000, time.Now()))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireBillPaid(t, fx.bill.ID, 6000)

	ids, err := database.FindBusinessIDsByStripeUserID(fx.account)
	require.NoError(t, err)
	require.Equal(t, []uint{other.ID}, ids, "the connect guard still looks at venues with Stripe on")
}

// payPalRefundEvent is a refund notice as PayPal documents it: the capture is
// only named by the "up" link, and custom_id may be missing.
func payPalRefundEvent(eventID, eventType, captureID, refundID, value, total, customID string) string {
	custom, breakdown := "", ""
	if customID != "" {
		custom = fmt.Sprintf(`"custom_id":%q,`, customID)
	}
	if total != "" {
		breakdown = fmt.Sprintf(`"seller_payable_breakdown":{"total_refunded_amount":{"currency_code":"USD","value":%q}},`, total)
	}
	return fmt.Sprintf(`{"id":%q,"event_type":%q,"resource_type":"refund","resource":{%s%s"id":%q,"status":"COMPLETED",
		"amount":{"currency_code":"USD","value":%q},
		"links":[{"rel":"self","href":"https://api.paypal.com/v2/payments/refunds/%s"},{"rel":"up","href":"https://api.paypal.com/v2/payments/captures/%s"}]}}`,
		eventID, eventType, custom, breakdown, refundID, value, refundID, captureID)
}

func sendPayPalRaw(t *testing.T, payload, signature string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/webhooks/paypal", bytes.NewReader([]byte(payload)))
	for key, value := range payPalContractHeaders(signature) {
		c.Request.Header.Set(key, value)
	}
	NewPluginHandlers(nil, nil).handlePaymentWebhook(c, "paypal")
	return w
}

func TestPayPalRefundNotice_BooksEachRefundOnce(t *testing.T) {
	driver := newPayPalContractWebhookDriver(t)
	bill := newProviderContractBill(t, driver.businessID, 10000)
	const captureID = "CAPTURE-R"
	w := driver.send(t, "completed", "WH-C", captureID, driver.businessID, bill.ID, 10000, "USD", 10000)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	turnPluginOff(t, driver.businessID) // refunds of earlier payments keep arriving

	send := func(payload string) {
		t.Helper()
		w := sendPayPalRaw(t, payload, "contract-behavior")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	custom := fmt.Sprintf("bill_%d_business_%d", bill.ID, driver.businessID)

	forged := sendPayPalRaw(t, payPalRefundEvent("WH-0", "PAYMENT.CAPTURE.REFUNDED", captureID, "R0", "30.00", "", ""), "wrong-account")
	require.NotEqual(t, http.StatusOK, forged.Code)
	requireBillPaid(t, bill.ID, 10000)

	send(payPalRefundEvent("WH-1", "PAYMENT.CAPTURE.REFUNDED", captureID, "R1", "30.00", "", custom)) // no total
	requireBillPaid(t, bill.ID, 7000)
	send(payPalRefundEvent("WH-2", "PAYMENT.CAPTURE.REFUNDED", captureID, "R2", "20.00", "50.00", "")) // no custom_id
	requireBillPaid(t, bill.ID, 5000)
	send(payPalRefundEvent("WH-2-again", "PAYMENT.CAPTURE.REFUNDED", captureID, "R2", "20.00", "50.00", ""))
	requireBillPaid(t, bill.ID, 5000)
	send(payPalRefundEvent("WH-3", "PAYMENT.CAPTURE.REVERSED", captureID, "R3", "10.00", "", ""))
	requireBillPaid(t, bill.ID, 4000)
	send(payPalRefundEvent("WH-4", "PAYMENT.CAPTURE.REFUNDED", captureID, "R4", "40.00", "100.00", custom))
	requireBillPaid(t, bill.ID, 0)

	unknown := sendPayPalRaw(t, payPalRefundEvent("WH-5", "PAYMENT.CAPTURE.REFUNDED", "CAPTURE-UNKNOWN", "R5", "1.00", "", ""), "contract-behavior")
	require.Equal(t, http.StatusBadRequest, unknown.Code)
}

// The notice PayPal sends after staff refund from the bill changes nothing.
func TestPayPalRefundNotice_AfterStaffRefund(t *testing.T) {
	driver := newPayPalContractWebhookDriver(t)
	migrateSplitPluginTables(t)
	bill := newProviderContractBill(t, driver.businessID, 10000)
	w := driver.send(t, "completed", "WH-C", "CAPTURE-S", driver.businessID, bill.ID, 10000, "USD", 10000)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	payment, err := database.GetPaymentByTxHash("plugin_CAPTURE-S")
	require.NoError(t, err)
	_, _, err = database.RefundBillPayment(bill.ID, payment.ID, "staff", "test")
	require.NoError(t, err)
	requireBillPaid(t, bill.ID, 0)

	w = sendPayPalRaw(t, payPalRefundEvent("WH-R", "PAYMENT.CAPTURE.REFUNDED", "CAPTURE-S", "R1", "100.00", "100.00", ""), "contract-behavior")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireBillPaid(t, bill.ID, 0)
	reloaded, err := database.GetPaymentByTxHash("plugin_CAPTURE-S")
	require.NoError(t, err)
	require.Equal(t, database.PaymentStatusRefunded, reloaded.Status)
	require.Equal(t, payment.Amount, reloaded.Amount)
}

// The sweep books a PayPal capture that was already partly refunded in full,
// tells staff once, and PayPal's own notice still takes the refund off once.
func TestReconcilePartlyRefundedPayPalCapture_AsksForReview(t *testing.T) {
	driver := newPayPalContractWebhookDriver(t)
	bill := newProviderContractBill(t, driver.businessID, 10000)
	newReconcileTracker(t, bill.ID, "paypal", "ORDER-P", 10000, time.Hour)
	paypalPlugin, _ := plugins.GetPluginByName("paypal")
	swept := registerReconcilingPlugin(t, "paypal")
	response := completedCapture("CAPTURE-P", bill.ID, 10000)
	response.RefundNeedsReview = true
	swept.responses["ORDER-P"] = response

	for range 2 {
		NewPluginHandlers(nil, nil).ReconcilePendingPluginPayments(t.Context(), 10)
	}
	requireBillPaid(t, bill.ID, 10000)
	var alerts []database.OperationalAlert
	require.NoError(t, database.GetDB().Where("business_id = ? AND alert_type = ?", driver.businessID, database.OperationalAlertTypePaymentRefundReview).Find(&alerts).Error)
	require.Len(t, alerts, 1)
	require.Contains(t, alerts[0].Title, "manual reconciliation")

	plugins.GlobalRegistry.RegisterPlugin(paypalPlugin)
	w := sendPayPalRaw(t, payPalRefundEvent("WH-P", "PAYMENT.CAPTURE.REFUNDED", "CAPTURE-P", "R1", "25.00", "25.00", ""), "contract-behavior")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireBillPaid(t, bill.ID, 7500)
	require.EqualValues(t, 1, countRefundReviewAlerts(t, driver.businessID))
}

func TestRefreshMercadoPagoTokens_KeepsTokenOfVenueThatTurnedItOff(t *testing.T) {
	setupHandlerTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Plugin{}, &database.BusinessPlugin{}))
	plugin := seedMercadoPagoPlugin(t)
	now := time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC)
	seed := func(status string) uint {
		business := createTestBusiness(t)
		require.NoError(t, database.EnableBusinessPlugin(business.ID, plugin.ID, map[string]interface{}{
			"connection_mode": "oauth", "access_token": "APP_USR-old-access-token-1234567890",
			"refresh_token": "TG-old-refresh-1234567890123456", "oauth_status": status,
			"token_expires_at": now.Add(24 * time.Hour).Format(time.RFC3339),
		}))
		turnPluginOff(t, business.ID)
		return business.ID
	}
	connected := seed("connected")
	revoked := seed("disconnected")

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"access_token":"APP_USR-new-access-token-1234567890","refresh_token":"TG-new-refresh-1234567890123456","public_key":"APP_USR-new","expires_in":21600,"user_id":42,"live_mode":true}`))
	}))
	defer server.Close()
	client := &mercadopago.OAuthClient{ClientID: "id", ClientSecret: "secret", BaseAPIURL: server.URL, HTTPClient: server.Client()}

	stats := RefreshMercadoPagoTokens(database.GetDBWrapper(), client, now)
	require.Equal(t, 1, calls)
	require.Equal(t, 1, stats.Refreshed)
	config, enabled, _, err := database.GetBusinessPluginConfigState(connected, "mercadopago")
	require.NoError(t, err)
	require.False(t, enabled, "a refresh must not turn it on")
	require.Equal(t, "APP_USR-new-access-token-1234567890", config["access_token"])
	config, _, _, err = database.GetBusinessPluginConfigState(revoked, "mercadopago")
	require.NoError(t, err)
	require.Equal(t, "APP_USR-old-access-token-1234567890", config["access_token"])
}
