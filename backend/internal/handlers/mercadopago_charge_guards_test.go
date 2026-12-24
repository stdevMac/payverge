package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func pollMercadoPagoOrder(t *testing.T, businessID uint, orderID string) string {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(businessID)}, {Key: "order_id", Value: orderID}}
	c.Request = httptest.NewRequest(http.MethodGet, "/orders/"+orderID, nil)
	NewPluginHandlers(nil, nil).GetMercadoPagoOrder(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return body["status"].(string)
}

func ageMercadoPagoTracker(t *testing.T, orderID string) {
	t.Helper()
	require.NoError(t, database.GetDB().Model(&database.AlternativePayment{}).Where("participant_addr = ?", orderID).
		UpdateColumn("updated_at", time.Now().Add(-time.Minute)).Error)
}

func TestPaidMercadoPagoOrderIsRecordedBeforeStaffAreTold(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	body = orderJSON(bill, "processed", "processed", "")

	// Just charged: the webhook gets the first chance.
	require.Equal(t, "recording", pollMercadoPagoOrder(t, bill.BusinessID, returnedMoneyOrderID))
	requireMPBillPaid(t, bill, 0, "not recorded yet")

	ageMercadoPagoTracker(t, returnedMoneyOrderID)
	require.Equal(t, "completed", pollMercadoPagoOrder(t, bill.BusinessID, returnedMoneyOrderID))
	requireMPBillPaid(t, bill, 5000, "recorded by the poll")
	require.Equal(t, "completed", pollMercadoPagoOrder(t, bill.BusinessID, returnedMoneyOrderID))
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 5000, "late webhook")
}

func TestPaidMercadoPagoOrderRecordFailureIsRetriedSlowly(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	// Paid, but the order names another bill: it must never count here.
	body = strings.Replace(orderJSON(bill, "processed", "processed", ""), fmt.Sprintf("bill_%d_", bill.ID), "bill_987_", 1)
	ageMercadoPagoTracker(t, returnedMoneyOrderID)
	require.Equal(t, "recording", pollMercadoPagoOrder(t, bill.BusinessID, returnedMoneyOrderID))
	requireMPBillPaid(t, bill, 0, "another bill")

	body = orderJSON(bill, "processed", "processed", "")
	require.Equal(t, "recording", pollMercadoPagoOrder(t, bill.BusinessID, returnedMoneyOrderID))
	requireMPBillPaid(t, bill, 0, "throttled")
}

func TestPaidMercadoPagoOrderSentBackIsNotCompleted(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	body = orderJSON(bill, "processed", "processed", "")
	// Cash closed the bill while the customer was paying.
	require.NoError(t, database.GetDB().Model(bill).Updates(map[string]any{
		"status": database.BillStatusClosed, "paid_amount": 5000}).Error)
	ageMercadoPagoTracker(t, returnedMoneyOrderID)
	require.Equal(t, "refunded", pollMercadoPagoOrder(t, bill.BusinessID, returnedMoneyOrderID))
	requireMPBillPaid(t, bill, 5000, "sent back")
}

type mpChargeCase struct {
	name string
	call func(*PluginHandlers, *gin.Context)
	body string
}

var mpChargeCases = []mpChargeCase{
	{"point", (*PluginHandlers).ChargeMercadoPagoPoint, `{"terminal_id":"T1","amount_cents":%d}`},
	{"qr", (*PluginHandlers).ChargeMercadoPagoQR, `{"amount_cents":%d}`},
}

func chargeMercadoPago(t *testing.T, tc mpChargeCase, bill *database.Bill, cents int64) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(bill.BusinessID)}, {Key: "bill_id", Value: fmt.Sprint(bill.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/charge", strings.NewReader(fmt.Sprintf(tc.body, cents)))
	c.Request.Header.Set("Content-Type", "application/json")
	tc.call(NewPluginHandlers(nil, nil), c)
	body := map[string]any{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
	return w.Code, body
}

// chargeAPI answers every call a charge makes and remembers the paths.
type chargeAPI struct {
	mu    sync.Mutex
	paths []string
	site  string
}

func (a *chargeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.paths = append(a.paths, r.Method+" "+r.URL.Path)
	switch {
	case r.URL.Path == "/users/me" && a.site == "":
		http.Error(w, `{"message":"down"}`, http.StatusInternalServerError)
	case r.URL.Path == "/users/me":
		_, _ = fmt.Fprintf(w, `{"id":777888,"site_id":%q}`, a.site)
	case r.URL.Path == "/v1/orders":
		_, _ = fmt.Fprintf(w, `{"id":"ORDGUARD","status":"created","type_response":{"qr_data":%q}}`, testQRPayload)
	default:
		http.Error(w, "unexpected", http.StatusTeapot)
	}
}

func (a *chargeAPI) count(path string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, p := range a.paths {
		if p == path {
			n++
		}
	}
	return n
}

func TestMercadoPagoChargeRefusesWhatTheBillDoesNotOwe(t *testing.T) {
	for _, tc := range mpChargeCases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			api := &chargeAPI{}
			business, _, _ := setupMercadoPagoPointHandlerTest(t, api.ServeHTTP)
			mergeMercadoPagoConfigFields(t, business.ID, database.MergeBusinessPluginConfigField{Key: "mp_external_pos_id", Value: "POS1"})

			above := createPointTestBill(t, business.ID, 5000, 2000)
			code, body := chargeMercadoPago(t, tc, above, 5000)
			require.Equal(t, http.StatusConflict, code, body)
			require.Equal(t, "mercadopago_balance_changed", body["code"])
			require.EqualValues(t, 3000, body["balance_cents"])

			for _, status := range []database.BillStatus{database.BillStatusPaid, database.BillStatusClosed, database.BillStatusVoided} {
				bill := createPointTestBill(t, business.ID, 5000, 0)
				require.NoError(t, database.GetDB().Model(bill).Update("status", status).Error)
				code, body = chargeMercadoPago(t, tc, bill, 1000)
				require.Equal(t, http.StatusConflict, code, status)
				require.Equal(t, "mercadopago_balance_changed", body["code"], status)
				require.EqualValues(t, 0, body["balance_cents"], status)
			}
			require.Zero(t, api.count("POST /v1/orders"))

			code, body = chargeMercadoPago(t, tc, above, 3000)
			require.Equal(t, http.StatusCreated, code, body)
		})
	}
}

func TestMercadoPagoChargeRefusesAnotherCurrency(t *testing.T) {
	for _, tc := range mpChargeCases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			api := &chargeAPI{site: "MLA"}
			business, _, _ := setupMercadoPagoPointHandlerTest(t, api.ServeHTTP)
			mergeMercadoPagoConfigFields(t, business.ID,
				database.MergeBusinessPluginConfigField{Key: "mp_external_pos_id", Value: "POS1"},
				database.MergeBusinessPluginConfigField{Key: "mp_site_id", Value: ""})
			require.NoError(t, database.GetDB().Model(business).Update("default_currency", "USD").Error)
			bill := createPointTestBill(t, business.ID, 5000, 0)

			for range 2 {
				code, body := chargeMercadoPago(t, tc, bill, 5000)
				require.Equal(t, http.StatusConflict, code, body)
				require.Equal(t, "mercadopago_currency_mismatch", body["code"])
			}
			require.Equal(t, 1, api.count("GET /users/me"), "the site is read once")
			require.Zero(t, api.count("POST /v1/orders"))

			require.NoError(t, database.GetDB().Model(business).Update("default_currency", "ARS").Error)
			code, body := chargeMercadoPago(t, tc, bill, 5000)
			require.Equal(t, http.StatusCreated, code, body)
		})
	}
}

func TestMercadoPagoChargeWorksWhenTheAccountCountryIsUnknown(t *testing.T) {
	api := &chargeAPI{}
	business, _, _ := setupMercadoPagoPointHandlerTest(t, api.ServeHTTP)
	mergeMercadoPagoConfigFields(t, business.ID, database.MergeBusinessPluginConfigField{Key: "mp_site_id", Value: ""})
	bill := createPointTestBill(t, business.ID, 5000, 0)
	code, body := chargeMercadoPago(t, mpChargeCases[0], bill, 5000)
	require.Equal(t, http.StatusCreated, code, body)
}
