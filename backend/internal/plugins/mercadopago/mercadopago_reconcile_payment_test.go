package mercadopago

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func mercadoPagoStub(t *testing.T, handle http.HandlerFunc) *MercadoPagoPlugin {
	t.Helper()
	server := httptest.NewServer(handle)
	t.Cleanup(server.Close)
	setupMercadoPagoRefundTestDB(t, server.URL)
	return NewMercadoPagoPlugin(services.NewPluginService(database.GetDBWrapper()))
}

const mercadoPagoTrackedPayment = `{"id":555,"status":"approved","currency_id":"USD","transaction_amount":12.34,
	"external_reference":"bill_99_business_42","metadata":{"payverge_tracker_id":"mp_tracker_mine"}}`

// MercadoPago has never heard of mp_tracker_ ids, so a lost webhook could not be
// repaired by asking for /v1/payments/<tracker>.
func TestReconcilePaymentFindsCheckoutPaymentByTracker(t *testing.T) {
	for name, tc := range map[string]struct {
		results    string
		wantID     string
		wantStatus string
	}{
		"approved after a rejected attempt": {`[
			{"id":111,"status":"approved","metadata":{"payverge_tracker_id":"mp_tracker_other"}},
			{"id":222,"status":"rejected","metadata":{"payverge_tracker_id":"mp_tracker_mine"}},
			{"id":555,"status":"approved","metadata":{"payverge_tracker_id":"mp_tracker_mine"}}]`, "555", "completed"},
		"only someone else's":  {`[{"id":111,"status":"approved","metadata":{"payverge_tracker_id":"mp_tracker_other"}}]`, "mp_tracker_mine", "pending"},
		"only rejected so far": {`[{"id":222,"status":"rejected","metadata":{"payverge_tracker_id":"mp_tracker_mine"}}]`, "mp_tracker_mine", "pending"},
		"nothing":              {`[]`, "mp_tracker_mine", "pending"},
	} {
		t.Run(name, func(t *testing.T) {
			plugin := mercadoPagoStub(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				switch r.URL.Path {
				case "/v1/payments/search":
					require.Equal(t, "bill_99_business_42", r.URL.Query().Get("external_reference"))
					_, _ = w.Write([]byte(`{"results":` + tc.results + `}`))
				case "/v1/payments/555":
					_, _ = w.Write([]byte(mercadoPagoTrackedPayment))
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			response, err := plugin.ReconcilePayment(42, 99, "mp_tracker_mine")
			require.NoError(t, err)
			require.True(t, response.Success)
			require.Equal(t, tc.wantID, response.PaymentID)
			require.Equal(t, tc.wantStatus, response.Status)
			if tc.wantStatus == "completed" {
				require.Equal(t, int64(1234), response.Amount)
				require.Equal(t, "USD", response.Currency)
			}
		})
	}
}

// A payment approved at once may only ever announce payment.created.
func TestPaymentCreatedWebhookSettlesTrackedCheckoutOnly(t *testing.T) {
	body := mercadoPagoTrackedPayment
	plugin := mercadoPagoStub(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/payments/555", r.URL.Path)
		_, _ = w.Write([]byte(body))
	})
	payload := []byte(`{"action":"payment.created","data":{"id":"555"}}`)

	response, err := plugin.HandleWebhook(42, payload, nil)
	require.NoError(t, err)
	require.True(t, response.Success)
	require.Equal(t, "completed", response.Status)
	require.Equal(t, uint(99), response.BillID)
	require.Equal(t, int64(1234), response.Amount)

	// The payment behind a Point/QR order is credited under the order id.
	body = `{"id":555,"status":"approved","currency_id":"USD","transaction_amount":12.34,"external_reference":"bill_99_business_42","metadata":{}}`
	response, err = plugin.HandleWebhook(42, payload, nil)
	require.NoError(t, err)
	require.True(t, response.Success)
	require.Empty(t, response.Status)
}

func TestCreateBillPaymentKeysAreUniquePerShareAndStablePerRetry(t *testing.T) {
	var keys []string
	plugin := mercadoPagoStub(t, func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("X-Idempotency-Key"))
		_, _ = w.Write([]byte(`{"id":"PREF","sandbox_init_point":"https://mercadopago.test/checkout"}`))
	})
	var trackers []string
	for _, share := range []uint{1, 2, 1} {
		response, err := plugin.CreateBillPayment(42, 99, 1000, "USD", map[string]interface{}{
			"return_url": "https://guest.test/ok", "cancel_url": "https://guest.test/no",
			"split_share_id": share, "bill_amount_cents": int64(1000), "tip_amount_cents": int64(0), "checkout_attempt": 0,
		})
		require.NoError(t, err)
		trackers = append(trackers, response.PaymentID)
	}
	require.NotEqual(t, keys[0], keys[1])
	require.Equal(t, keys[0], keys[2])
	require.NotEqual(t, trackers[0], trackers[1])
	require.Equal(t, trackers[0], trackers[2], "a replayed preference carries the first tracker id")
}
