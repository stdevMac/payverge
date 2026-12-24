package mercadopago

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// Turning Mercado Pago off stops new charges, not the refund, status, webhook
// or return of money that was already taken.
func TestMercadoPagoTurnedOffStillServesExistingPayments(t *testing.T) {
	refunds := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/refunds") {
			refunds++
			_, _ = w.Write([]byte(`{"id":1,"status":"approved"}`))
			return
		}
		require.Equal(t, http.MethodGet, r.Method, r.URL.Path)
		_, _ = w.Write([]byte(`{"id":987654,"status":"approved","currency_id":"USD","transaction_amount":12.34,
			"external_reference":"bill_99_business_42","metadata":{"bill_id":99,"business_id":42}}`))
	}))
	defer server.Close()
	setupMercadoPagoRefundTestDB(t, server.URL)
	require.NoError(t, database.GetDB().Model(&database.BusinessPlugin{}).Where("1 = 1").Update("is_enabled", false).Error)
	plugin := NewMercadoPagoPlugin(services.NewPluginService(database.GetDBWrapper()))

	require.NoError(t, plugin.RefundPayment(42, "987654", 1234))
	require.Equal(t, 1, refunds)
	_, err := plugin.GetPaymentStatus(42, "987654")
	require.NoError(t, err)
	response, err := plugin.HandleWebhook(42, []byte(`{"action":"payment.updated","data":{"id":"987654"}}`), nil)
	require.NoError(t, err)
	require.Equal(t, "completed", response.Status)
	response, err = plugin.CapturePaymentReturn(42, 99, "987654")
	require.NoError(t, err)
	require.Equal(t, "completed", response.Status)

	_, err = plugin.CreateBillPayment(42, 99, 1234, "USD", nil)
	require.Error(t, err, "a new charge needs Mercado Pago turned on")
}
