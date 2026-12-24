package handlers

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const (
	testMPAccount      = "634060442"
	testMPChargebackID = "234000062890696000"
)

// postApplicationNotice posts to the URL the setup guide gives, without the venue.
func postApplicationNotice(secret, signedID, payload string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	ts := time.Now().UnixMilli()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/mercadopago?data.id="+signedID, bytes.NewBufferString(payload))
	manifest := fmt.Sprintf("id:%s;request-id:req;ts:%d;", signedID, ts)
	c.Request.Header.Set("x-signature", fmt.Sprintf("ts=%d,v1=%s", ts, contractHMACHex(secret, []byte(manifest))))
	c.Request.Header.Set("x-request-id", "req")
	NewPluginHandlers(nil, nil).HandleMercadoPagoWebhook(c)
	return w
}

// postChargeback sends MercadoPago's documented chargeback notice for payment 777.
func postChargeback(secret string) *httptest.ResponseRecorder {
	return postApplicationNotice(secret, testMPChargebackID, `{"actions":["changed_case_status"],"api_version":"v1","application_id":1,
		"data":{"checkout":"PRO","date_updated":"2026-12-01T00:00:00Z","id":`+testMPChargebackID+`,"payment_id":777,"product_id":"p","site_id":"MLA","transaction_intent_id":""},
		"date_created":"2026-12-01T00:00:00Z","id":106081190,"live_mode":true,"type":"topic_chargebacks_wh","user_id":`+testMPAccount+`,"version":1}`)
}

func postApplicationPayment(secret string) *httptest.ResponseRecorder {
	return postApplicationNotice(secret, "777", `{"action":"payment.updated","type":"payment","data":{"id":"777"},"user_id":`+testMPAccount+`}`)
}

// setupChargebackTest serves payment and order bodies apart.
func setupChargebackTest(t *testing.T, payment, order *string) *database.Business {
	t.Helper()
	business, _, plugin := setupMercadoPagoPointHandlerTest(t, func(w http.ResponseWriter, r *http.Request) {
		body := *payment
		switch {
		case r.URL.Path == "/users/me":
			body = `{"id":` + testMPAccount + `,"site_id":"MLA"}`
		case strings.HasPrefix(r.URL.Path, "/v1/orders/"):
			body = *order
		}
		if body == "" {
			http.Error(w, `{"error":"order_not_found"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	})
	// The first in-person charge learns the account.
	require.NoError(t, database.MergeBusinessPluginConfigFields(business.ID, "mercadopago", database.MergeBusinessPluginConfigField{Key: "mp_site_id", Value: ""}))
	require.Equal(t, "ARS", plugin.AccountCurrency(business.ID))
	return business
}

func trackedMPBill(t *testing.T, businessID uint, trackerID string) *database.Bill {
	t.Helper()
	bill := createPointTestBill(t, businessID, 5000, 0)
	_, err := NewPluginHandlers(nil, nil).storePluginPaymentRecord(bill.ID, businessID, "mercadopago", trackerID, 5000, "ARS", 5000, 0, nil)
	require.NoError(t, err)
	return bill
}

func TestMercadoPagoChargebackNoticeOfCheckoutPayment(t *testing.T) {
	var payment, order string
	business := setupChargebackTest(t, &payment, &order)
	bill := trackedMPBill(t, business.ID, "mp_tracker_x")
	payment = paymentJSON(bill, "approved", "accredited", 0)
	sendMercadoPagoNotice(t, bill, "payment.updated", "777")
	requireMPBillPaid(t, bill, 5000, "capture")

	payment = paymentJSON(bill, "charged_back", "in_process", 0)
	require.NotEqual(t, http.StatusOK, postChargeback("forged").Code)
	requireMPBillPaid(t, bill, 5000, "forged notice")
	for range 2 {
		w := postChargeback("mp-point-webhook-secret")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		requireMPBillPaid(t, bill, 0, "chargeback")
		require.EqualValues(t, 1, refundReviewAlerts(t, bill))
	}
	payment = paymentJSON(bill, "charged_back", "reimbursed", 0)
	require.Equal(t, http.StatusOK, postChargeback("mp-point-webhook-secret").Code)
	requireMPBillPaid(t, bill, 5000, "won")
}

func TestMercadoPagoChargebackNoticeOfOrder(t *testing.T) {
	var payment, order string
	business := setupChargebackTest(t, &payment, &order)
	bill := trackedMPBill(t, business.ID, returnedMoneyOrderID)
	withReference := func(status, detail, reference string) string {
		return strings.Replace(orderJSON(bill, status, detail, ""), `"id":"PAY01"`, `"id":"PAY01","reference_id":`+reference, 1)
	}
	orderPayment := func(status, detail string) string {
		return strings.Replace(paymentJSON(bill, status, detail, 0), `"payverge_tracker_id":"mp_tracker_x"`, "", 1)
	}

	// Before the payment is recorded MercadoPago is asked to come back.
	payment = orderPayment("charged_back", "in_process")
	order = withReference("processed", "processed", `"777"`)
	require.Equal(t, http.StatusServiceUnavailable, postChargeback("mp-point-webhook-secret").Code)
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 5000, "capture")

	// Another payment's chargeback, or an order MercadoPago no longer serves.
	for _, other := range []string{withReference("processed", "processed", `"778"`), ""} {
		order = other
		require.Equal(t, http.StatusServiceUnavailable, postChargeback("mp-point-webhook-secret").Code)
		requireMPBillPaid(t, bill, 5000, "not matched")
		payment = orderPayment("approved", "accredited")
		require.Equal(t, http.StatusOK, postChargeback("mp-point-webhook-secret").Code)
		requireMPBillPaid(t, bill, 5000, "never credited under the payment id")
		payment = orderPayment("charged_back", "in_process")
	}

	order = withReference("charged_back", "in_process", "777")
	for range 2 {
		w := postChargeback("mp-point-webhook-secret")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		requireMPBillPaid(t, bill, 0, "chargeback")
		require.EqualValues(t, 1, refundReviewAlerts(t, bill))
	}
	payment = orderPayment("approved", "accredited")
	require.Equal(t, http.StatusOK, postChargeback("mp-point-webhook-secret").Code)
	requireMPBillPaid(t, bill, 5000, "won")
}

// Two venues of one owner share the account, and the owner may sell elsewhere too.
func TestMercadoPagoChargebackNoticeOfSharedAccount(t *testing.T) {
	var payment, order string
	first := setupChargebackTest(t, &payment, &order)
	second := createTestBusiness(t)
	require.NoError(t, database.GetDB().Model(second).Update("default_currency", "ARS").Error)
	cfg, _, _, err := database.GetBusinessPluginConfigState(first.ID, "mercadopago")
	require.NoError(t, err)
	var row database.Plugin
	require.NoError(t, database.GetDB().Where("name = ?", "mercadopago").First(&row).Error)
	require.NoError(t, database.EnableBusinessPlugin(second.ID, row.ID, cfg))

	bill := trackedMPBill(t, second.ID, returnedMoneyOrderID)
	order = strings.Replace(orderJSON(bill, "processed", "processed", ""), `"id":"PAY01"`, `"id":"PAY01","reference_id":"777"`, 1)
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)
	payment = strings.Replace(paymentJSON(bill, "charged_back", "in_process", 0), `"payverge_tracker_id":"mp_tracker_x"`, "", 1)
	w := postChargeback("mp-point-webhook-secret")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireMPBillPaid(t, bill, 0, "chargeback of the second venue")

	payment = `{"id":777,"status":"charged_back","transaction_amount":50,"external_reference":"web-shop-1"}`
	w = postChargeback("mp-point-webhook-secret")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestMercadoPagoApplicationPaymentNoticeIsAcknowledged(t *testing.T) {
	var payment, order string
	business := setupChargebackTest(t, &payment, &order)
	bill := trackedMPBill(t, business.ID, returnedMoneyOrderID)
	payment = paymentJSON(bill, "approved", "accredited", 0)
	require.NotEqual(t, http.StatusOK, postApplicationPayment("forged").Code)
	w := postApplicationPayment("mp-point-webhook-secret")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireMPBillPaid(t, bill, 0, "settles under its order id only")

	// The instance's own application, for a seller that is not here.
	require.NoError(t, database.GetDB().Where("1 = 1").Delete(&database.BusinessPlugin{}).Error)
	t.Setenv("MERCADOPAGO_WEBHOOK_SECRET", "application-secret")
	w = postApplicationPayment("application-secret")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, http.StatusOK, postChargeback("application-secret").Code)
	require.NotEqual(t, http.StatusOK, postChargeback("forged").Code)
}
