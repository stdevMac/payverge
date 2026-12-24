package paypal

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func paypalStub(t *testing.T, handle http.HandlerFunc) *PayPalPlugin {
	t.Helper()
	resetPayPalTokenCache()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/oauth2/token" {
			_, _ = w.Write([]byte(`{"access_token":"token"}`))
			return
		}
		handle(w, r)
	}))
	t.Cleanup(server.Close)
	setupPayPalRefundTestDB(t, server.URL)
	return NewPayPalPlugin(services.NewPluginService(database.GetDBWrapper()))
}

func paypalOrderJSON(orderStatus, captureStatus string) string {
	return fmt.Sprintf(`{"id":"ORDER-1","status":%q,"purchase_units":[{"custom_id":"bill_7_business_42","payments":{"captures":[
		{"id":"CAPTURE-1","status":%q,"amount":{"value":"28.00","currency_code":"USD"}}]}}]}`, orderStatus, captureStatus)
}

// Only a completed capture is money. An approved order, or a completed order
// whose capture is under review, declined or refunded, is not.
func TestReconcilePaymentReportsCapturedMoneyOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		order      string
		wantID     string
		wantStatus string
	}{
		"captured":           {paypalOrderJSON("COMPLETED", "COMPLETED"), "CAPTURE-1", "completed"},
		"partially refunded": {paypalOrderJSON("COMPLETED", "PARTIALLY_REFUNDED"), "CAPTURE-1", "completed"},
		"under review":       {paypalOrderJSON("COMPLETED", "PENDING"), "CAPTURE-1", "pending"},
		"declined":           {paypalOrderJSON("COMPLETED", "DECLINED"), "CAPTURE-1", "failed"},
		"refunded":           {paypalOrderJSON("COMPLETED", "REFUNDED"), "CAPTURE-1", "refunded"},
		"approved":           {`{"status":"APPROVED"}`, "ORDER-1", "approved"},
		"created":            {`{"status":"CREATED"}`, "ORDER-1", "pending"},
		"voided":             {`{"status":"VOIDED"}`, "ORDER-1", "expired"},
	} {
		t.Run(name, func(t *testing.T) {
			plugin := paypalStub(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method, "reconciliation lookups never move money")
				require.Equal(t, "/v2/checkout/orders/ORDER-1", r.URL.Path)
				_, _ = w.Write([]byte(tc.order))
			})
			response, err := plugin.ReconcilePayment(42, 7, "ORDER-1")
			require.NoError(t, err)
			require.True(t, response.Success)
			require.Equal(t, tc.wantID, response.PaymentID)
			require.Equal(t, tc.wantStatus, response.Status)
			require.Equal(t, name == "partially refunded", response.RefundNeedsReview)
			require.Nil(t, response.RefundedCumulativeCents, "the capture does not say how much was refunded")
			if tc.wantStatus == "completed" {
				require.Equal(t, int64(2800), response.Amount)
				require.Equal(t, "USD", response.Currency)
				require.Equal(t, uint(7), response.BillID)
			}
		})
	}
}

func TestReconcilePaymentUnknownOrder(t *testing.T) {
	captureStatus := http.StatusNotFound
	plugin := paypalStub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/payments/captures/ID-1" && captureStatus == http.StatusOK {
			_, _ = w.Write([]byte(`{"id":"ID-1","status":"COMPLETED","custom_id":"bill_7_business_42","amount":{"value":"28.00","currency_code":"USD"}}`))
			return
		}
		http.Error(w, `{"name":"RESOURCE_NOT_FOUND"}`, http.StatusNotFound)
	})
	response, err := plugin.ReconcilePayment(42, 7, "ID-1")
	require.NoError(t, err)
	require.Equal(t, "pending", response.Status)

	captureStatus = http.StatusOK
	response, err = plugin.ReconcilePayment(42, 7, "ID-1")
	require.NoError(t, err)
	require.Equal(t, "completed", response.Status)
	require.Equal(t, int64(2800), response.Amount)
}

func TestCapturePaymentReturnDoesNotCompletePendingCapture(t *testing.T) {
	plugin := paypalStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(paypalOrderJSON("COMPLETED", "PENDING")))
	})
	response, err := plugin.CapturePaymentReturn(42, 7, "ORDER-1")
	require.NoError(t, err)
	require.Equal(t, "pending", response.Status)

	webhook, err := plugin.HandleWebhook(42, []byte(`{"event_type":"CHECKOUT.ORDER.APPROVED","resource":{"id":"ORDER-1"}}`), nil)
	require.NoError(t, err)
	require.True(t, webhook.Success)
	require.Equal(t, "pending", webhook.Status)
}

func TestCreateBillPaymentKeysAreUniquePerShareAndStablePerRetry(t *testing.T) {
	previous := callbackBaseURL
	callbackBaseURL = func() string { return "https://api.guest.test" }
	t.Cleanup(func() { callbackBaseURL = previous })
	var keys []string
	plugin := paypalStub(t, func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("PayPal-Request-Id"))
		_, _ = w.Write([]byte(`{"id":"ORDER-1","links":[]}`))
	})
	for _, share := range []uint{1, 2, 1} {
		_, err := plugin.CreateBillPayment(42, 7, 1000, "USD", map[string]interface{}{"split_share_id": share, "checkout_attempt": 0})
		require.NoError(t, err)
	}
	require.NotEqual(t, keys[0], keys[1])
	require.Equal(t, keys[0], keys[2])
}
