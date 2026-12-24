package stripe

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func stubStripePayments(t *testing.T) *int {
	t.Helper()
	refunds := 0
	t.Cleanup(interceptStripeHTTP(t, func(r *http.Request, _ string) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/refunds":
			refunds++
			return stripeJSONResponse(http.StatusOK, map[string]interface{}{"id": "re_1", "object": "refund", "status": "succeeded"}), nil
		case "/v1/checkout/sessions", "/v1/checkout/sessions/cs_1":
			session := map[string]interface{}{
				"id": "cs_1", "object": "checkout.session", "status": "complete", "payment_status": "paid",
				"payment_intent": "pi_1", "amount_total": 2800, "currency": "usd",
				"metadata": map[string]string{"bill_id": "7", "business_id": "42"},
			}
			if r.URL.Path == "/v1/checkout/sessions" {
				session = map[string]interface{}{"object": "list", "data": []interface{}{session}}
			}
			return stripeJSONResponse(http.StatusOK, session), nil
		default:
			return stripeJSONResponse(http.StatusOK, map[string]interface{}{
				"id": "pi_1", "object": "payment_intent", "status": "succeeded", "amount": 2800, "amount_received": 2800, "currency": "usd",
				"metadata": map[string]string{"bill_id": "7", "business_id": "42"},
			}), nil
		}
	}))
	return &refunds
}

// Turning Stripe off stops new charges, not the refund, status or
// reconciliation of money that was already taken.
func TestStripeTurnedOffStillServesExistingPayments(t *testing.T) {
	setupStripeRefundTestDB(t, map[string]interface{}{"secret_key": "sk_test_refund", "publishable_key": "pk_test_refund"})
	refunds := stubStripePayments(t)
	require.NoError(t, database.GetDB().Model(&database.BusinessPlugin{}).Where("1 = 1").Update("is_enabled", false).Error)
	plugin := NewStripePlugin(services.NewPluginService(database.GetDBWrapper()))

	require.NoError(t, plugin.RefundPayment(42, "pi_1", 2800))
	require.Equal(t, 1, *refunds)
	response, err := plugin.ReconcilePayment(42, 7, "pi_1")
	require.NoError(t, err)
	require.Equal(t, "completed", response.Status)
	_, err = plugin.GetPaymentStatus(42, "cs_1")
	require.NoError(t, err)

	_, err = plugin.CreateBillPayment(42, 7, 1000, "USD", nil)
	require.Error(t, err, "a new charge needs Stripe turned on")
}

func TestStripeTestKeysRefusedInProduction(t *testing.T) {
	t.Setenv("PLUGIN_SECRET_KEY", "payverge-hermetic-test-key-00000")
	// A restricted test key saved by an earlier release takes no new payments,
	// but its old ones can still be refunded.
	setupStripeRefundTestDB(t, map[string]interface{}{"secret_key": "rk_test_refund", "publishable_key": "pk_test_refund"})
	refunds := stubStripePayments(t)
	plugin := NewStripePlugin(services.NewPluginService(database.GetDBWrapper()))
	t.Setenv("ENV", "production")
	_, err := plugin.CreateBillPayment(42, 7, 1000, "USD", nil)
	require.ErrorIs(t, err, errStripeTestKeyInProduction)
	require.NoError(t, plugin.RefundPayment(42, "pi_1", 2800))
	require.Equal(t, 1, *refunds)

	for _, keys := range [][2]string{
		{"sk_test_abcdefghijk", "pk_live_abcdefghijk"},
		{"rk_test_abcdefghijk", "pk_live_abcdefghijk"},
		{"sk_live_abcdefghijk", "pk_test_abcdefghijk"},
	} {
		require.ErrorIs(t, plugin.Initialize(42, map[string]interface{}{"secret_key": keys[0], "publishable_key": keys[1]}), errStripeTestKeyInProduction, keys)
	}
}
