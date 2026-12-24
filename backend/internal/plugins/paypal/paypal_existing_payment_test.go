package paypal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

type paypalTransport http.HandlerFunc

func (h paypalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	if r.URL.Path == "/v1/oauth2/token" {
		_, _ = w.Write([]byte(`{"access_token":"token"}`))
	} else {
		h(w, r)
	}
	return w.Result(), nil
}

// paypalFake answers every PayPal call in process, at PayPal's real addresses.
func paypalFake(t *testing.T, handle http.HandlerFunc) *PayPalPlugin {
	t.Helper()
	resetPayPalTokenCache()
	original := http.DefaultTransport
	http.DefaultTransport = paypalTransport(handle)
	t.Cleanup(func() { http.DefaultTransport = original; resetPayPalTokenCache() })
	setupPayPalRefundTestDB(t, "")
	return NewPayPalPlugin(services.NewPluginService(database.GetDBWrapper()))
}

// Turning PayPal off stops new charges, not the refund, status or
// reconciliation of money that was already taken.
func TestPayPalTurnedOffStillServesExistingPayments(t *testing.T) {
	for _, tc := range []struct {
		name   string
		model  interface{}
		column string
	}{
		{"by the venue", &database.BusinessPlugin{}, "is_enabled"},
		{"by the platform", &database.Plugin{}, "is_active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refunds := 0
			plugin := paypalFake(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/refund"):
					refunds++
					_, _ = w.Write([]byte(`{"id":"REFUND-1","status":"COMPLETED"}`))
				case r.URL.Path == "/v2/payments/captures/CAPTURE-1":
					_, _ = w.Write([]byte(`{"id":"CAPTURE-1","status":"COMPLETED","amount":{"value":"28.00","currency_code":"USD"}}`))
				case r.Method == http.MethodGet:
					_, _ = w.Write([]byte(paypalOrderJSON("COMPLETED", "COMPLETED")))
				default:
					t.Errorf("unexpected PayPal call %s %s", r.Method, r.URL.Path)
				}
			})
			require.NoError(t, database.GetDB().Model(tc.model).Where("1 = 1").Update(tc.column, false).Error)

			require.NoError(t, plugin.RefundPayment(42, "CAPTURE-1", 2800))
			require.Equal(t, 1, refunds)
			response, err := plugin.ReconcilePayment(42, 7, "ORDER-1")
			require.NoError(t, err)
			require.Equal(t, "completed", response.Status)
			_, err = plugin.GetPaymentStatus(42, "ORDER-1")
			require.NoError(t, err)

			_, err = plugin.CreateBillPayment(42, 7, 1000, "USD", nil)
			require.Error(t, err, "a new charge needs PayPal turned on")
		})
	}
}

// A sandbox account settles real bills with play money, so a live server
// neither saves one nor charges through one. Older sandbox payments can still
// be refunded.
func TestPayPalSandboxRefusedInProduction(t *testing.T) {
	t.Setenv("PLUGIN_SECRET_KEY", "payverge-hermetic-test-key-00000")
	plugin := paypalFake(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/refund"):
			_, _ = w.Write([]byte(`{"id":"REFUND-1","status":"COMPLETED"}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"CAPTURE-1","status":"COMPLETED","amount":{"value":"28.00","currency_code":"USD"}}`))
		default:
			_, _ = w.Write([]byte(`{"id":"ORDER-9","status":"CREATED","links":[{"rel":"approve","href":"https://paypal.test/approve"}]}`))
		}
	})
	config := map[string]interface{}{
		"client_id": "client-id-12345678901234567890", "client_secret": "client-secret-12345678901234567890",
		"environment": "sandbox", "webhook_id": "WH123", "base_url": "https://venue.example",
	}
	t.Setenv("ENV", "production")
	require.ErrorContains(t, plugin.Initialize(42, config), "sandbox")
	_, err := plugin.CreateBillPayment(42, 7, 1000, "USD", nil)
	require.ErrorContains(t, err, "sandbox")
	require.NoError(t, plugin.RefundPayment(42, "CAPTURE-1", 2800))
}
