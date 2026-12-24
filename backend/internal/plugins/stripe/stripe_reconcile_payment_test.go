package stripe

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func TestReconcilePaymentUsesPaymentIntentAndProviderAmounts(t *testing.T) {
	session := func(status, paymentStatus string, refunded float64) map[string]interface{} {
		return map[string]interface{}{
			"id": "cs_1", "status": status, "payment_status": paymentStatus,
			"amount_total": 2800, "currency": "usd",
			"metadata": map[string]interface{}{"bill_id": "7", "bill_amount_cents": "2500", "tip_amount_cents": "300"},
			"payment_intent": map[string]interface{}{
				"id": "pi_1", "latest_charge": map[string]interface{}{"amount_refunded": refunded},
			},
		}
	}
	for name, tc := range map[string]struct {
		tracker    string
		session    map[string]interface{}
		wantID     string
		wantStatus string
		cumulative int64
	}{
		"paid":               {"cs_1", session("complete", "paid", 0), "pi_1", "completed", 0},
		"renamed tracker":    {"pi_1", session("complete", "paid", 0), "pi_1", "completed", 0},
		"partially refunded": {"cs_1", session("complete", "paid", 500), "pi_1", "completed", 500},
		"refunded":           {"cs_1", session("complete", "paid", 2800), "pi_1", "refunded", 2800},
		"async unpaid":       {"cs_1", session("complete", "unpaid", 0), "cs_1", "pending", 0},
		"open":               {"cs_1", session("open", "unpaid", 0), "cs_1", "pending", 0},
		"expired":            {"cs_1", session("expired", "unpaid", 0), "cs_1", "expired", 0},
	} {
		t.Run(name, func(t *testing.T) {
			setupStripeRefundTestDB(t, map[string]interface{}{"secret_key": "sk_test_refund", "publishable_key": "pk_test_refund"})
			defer interceptStripeHTTP(t, func(r *http.Request, _ string) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				if r.URL.Path == "/v1/checkout/sessions" {
					require.Equal(t, "pi_1", r.URL.Query().Get("payment_intent"))
					return stripeJSONResponse(http.StatusOK, map[string]interface{}{"data": []interface{}{map[string]interface{}{"id": "cs_1"}}}), nil
				}
				require.Equal(t, "/v1/checkout/sessions/cs_1", r.URL.Path)
				return stripeJSONResponse(http.StatusOK, tc.session), nil
			})()
			response, err := NewStripePlugin(services.NewPluginService(database.GetDBWrapper())).ReconcilePayment(42, 7, tc.tracker)
			require.NoError(t, err)
			require.True(t, response.Success)
			require.Equal(t, tc.wantID, response.PaymentID)
			require.Equal(t, tc.wantStatus, response.Status)
			if tc.wantStatus != "completed" {
				return
			}
			require.Equal(t, uint(7), response.BillID)
			require.Equal(t, int64(2800), response.Amount)
			require.Equal(t, "USD", response.Currency)
			if tc.cumulative == 0 {
				require.Nil(t, response.RefundedCumulativeCents)
			} else {
				require.Equal(t, tc.cumulative, *response.RefundedCumulativeCents)
			}
		})
	}
}

// Two equal split shares on one bill used to get the same key, so Stripe handed
// the second guest the first guest's session.
func TestCreateBillPaymentKeysAreUniquePerShareAndStablePerRetry(t *testing.T) {
	setupStripeRefundTestDB(t, map[string]interface{}{"secret_key": "sk_test_refund", "publishable_key": "pk_test_refund"})
	var keys []string
	defer interceptStripeHTTP(t, func(r *http.Request, _ string) (*http.Response, error) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		return stripeJSONResponse(http.StatusOK, map[string]interface{}{"id": "cs", "url": "https://checkout.test/cs"}), nil
	})()
	plugin := NewStripePlugin(services.NewPluginService(database.GetDBWrapper()))
	for _, share := range []uint{1, 2, 1} {
		_, err := plugin.CreateBillPayment(42, 7, 1000, "USD", map[string]interface{}{
			"return_url": "https://guest.test/ok", "cancel_url": "https://guest.test/no",
			"split_share_id": share, "bill_amount_cents": int64(1000), "tip_amount_cents": int64(0), "checkout_attempt": 0,
		})
		require.NoError(t, err)
	}
	require.NotEqual(t, keys[0], keys[1])
	require.Equal(t, keys[0], keys[2])
}
