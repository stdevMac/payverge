package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

const returnedMoneyOrderID = "ORD01RETURNEDMONEY"

// setupReturnedMoneyTest serves whatever *body holds as the order or payment and
// gives the bill a tracker of paymentID.
func setupReturnedMoneyTest(t *testing.T, body *string, paymentID string) *database.Bill {
	t.Helper()
	gin.SetMode(gin.TestMode)
	business, _, _ := setupMercadoPagoPointHandlerTest(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(*body))
	})
	bill := createPointTestBill(t, business.ID, 5000, 0)
	_, err := NewPluginHandlers(nil, nil).storePluginPaymentRecord(bill.ID, business.ID, "mercadopago", paymentID, 5000, "ARS", 5000, 0, nil)
	require.NoError(t, err)
	return bill
}

func sendMercadoPagoNotice(t *testing.T, bill *database.Bill, action, id string) {
	t.Helper()
	w := postMercadoPagoNotice(t, bill, action, id)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func postMercadoPagoNotice(t *testing.T, bill *database.Bill, action, id string) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"action": action, "data": map[string]any{"id": id}})
	require.NoError(t, err)
	ts := time.Now().UnixMilli()
	manifest := fmt.Sprintf("id:%s;request-id:req;ts:%d;", strings.ToLower(id), ts)
	target := "/webhooks/mercadopago?data.id=" + id
	if strings.HasPrefix(action, "payment.") {
		target += fmt.Sprintf("&business_id=%d", bill.BusinessID)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
	c.Request.Header.Set("x-signature", fmt.Sprintf("ts=%d,v1=%s", ts, contractHMACHex("mp-point-webhook-secret", []byte(manifest))))
	c.Request.Header.Set("x-request-id", "req")
	NewPluginHandlers(nil, nil).handlePaymentWebhook(c, "mercadopago")
	return w
}

func requireMPBillPaid(t *testing.T, bill *database.Bill, want int64, note string) {
	t.Helper()
	fresh, _, err := database.GetBillByIDLean(bill.ID)
	require.NoError(t, err)
	require.Equal(t, want, fresh.PaidAmount, note)
}

func refundReviewAlerts(t *testing.T, bill *database.Bill) int64 {
	t.Helper()
	var n int64
	require.NoError(t, database.GetDB().Model(&database.OperationalAlert{}).
		Where("business_id = ? AND alert_type = ?", bill.BusinessID, database.OperationalAlertTypePaymentRefundReview).Count(&n).Error)
	return n
}

func orderJSON(bill *database.Bill, status, detail, refunds string) string {
	return fmt.Sprintf(`{"id":%q,"status":%q,"status_detail":%q,"currency_id":"ARS","external_reference":"bill_%d_business_%d",
		"transactions":{"payments":[{"id":"PAY01","amount":"50.00"}],"refunds":[%s]}}`,
		returnedMoneyOrderID, status, detail, bill.ID, bill.BusinessID, refunds)
}

func TestMercadoPagoOrderRefundsReachTheBill(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)

	body = orderJSON(bill, "processed", "processed", "")
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 5000, "capture")
	require.Zero(t, refundReviewAlerts(t, bill))

	// Open bills and guests' split panels hear of it without a reload.
	require.NoError(t, database.GetDB().AutoMigrate(&database.BillSplitShare{}))
	var heard []<-chan events.BusinessEvent
	for _, topic := range []string{"bill.updated", "bill.split.updated"} {
		ch, _, stop := events.GetHub().SubscribeWithReplayTopic(bill.BusinessID, 0, topic)
		defer stop()
		heard = append(heard, ch)
	}
	first := `{"id":"REF1","amount":"20.00","status":"processed"}`
	body = orderJSON(bill, "processed", "partially_refunded", first+`,{"id":"REFX","amount":"5.00","status":"failed"}`)
	sendMercadoPagoNotice(t, bill, "order.refunded", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 3000, "first partial refund; the failed one does not count")
	require.EqualValues(t, 1, refundReviewAlerts(t, bill))
	for i, ch := range heard {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Errorf("refund event %d was not announced", i)
		}
	}
	sendMercadoPagoNotice(t, bill, "order.refunded", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 3000, "replay")

	// The amount may come as a number.
	body = orderJSON(bill, "processed", "partially_refunded", first+`,{"id":"REF2","amount":10,"status":"processed"}`)
	sendMercadoPagoNotice(t, bill, "order.partially_refunded", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 2000, "second partial refund")

	// Fully refunded, although not every refund row is listed.
	body = orderJSON(bill, "refunded", "refunded", first)
	sendMercadoPagoNotice(t, bill, "order.refunded", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 0, "full refund")
	sendMercadoPagoNotice(t, bill, "order.refunded", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 0, "replayed full refund")
}

func TestMercadoPagoOrderPartialRefundWithoutAmountAsksStaff(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	body = orderJSON(bill, "processed", "partially_refunded", "")
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 5000, "amount unknown")
	require.EqualValues(t, 1, refundReviewAlerts(t, bill))
}

func TestMercadoPagoOrderNoticeOfStaffRefundIsNotDeductedTwice(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	body = orderJSON(bill, "processed", "processed", "")
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)

	payment, err := database.GetPaymentByTxHash("plugin_" + returnedMoneyOrderID)
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Model(payment).Update("status", database.PaymentStatusRefundPending).Error)
	body = orderJSON(bill, "refunded", "refunded", `{"id":"REF1","amount":"50.00","status":"processed"}`)
	require.Equal(t, http.StatusServiceUnavailable, postMercadoPagoNotice(t, bill, "order.refunded", returnedMoneyOrderID).Code)

	require.NoError(t, database.GetDB().AutoMigrate(&database.BillSplitShare{}))
	_, _, err = database.RefundBillPayment(bill.ID, payment.ID, "staff", "test")
	require.NoError(t, err)
	requireMPBillPaid(t, bill, 0, "staff refund")
	sendMercadoPagoNotice(t, bill, "order.refunded", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 0, "notice of the staff refund")
	require.Zero(t, refundReviewAlerts(t, bill))
}

func TestMercadoPagoOrderChargebackLostAndWon(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	body = orderJSON(bill, "processed", "processed", "")
	sendMercadoPagoNotice(t, bill, "order.processed", returnedMoneyOrderID)

	refund := `{"id":"REF1","amount":"20.00","status":"processed"}`
	// The refund and the chargeback of the rest are first heard of together.
	body = orderJSON(bill, "charged_back", "in_process", refund)
	sendMercadoPagoNotice(t, bill, "order.charged_back", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 0, "chargeback")
	require.EqualValues(t, 1, refundReviewAlerts(t, bill))
	body = orderJSON(bill, "charged_back", "settled", refund)
	sendMercadoPagoNotice(t, bill, "order.charged_back", returnedMoneyOrderID)
	requireMPBillPaid(t, bill, 0, "lost")
	body = orderJSON(bill, "charged_back", "reimbursed", refund)
	for range 2 {
		sendMercadoPagoNotice(t, bill, "order.charged_back", returnedMoneyOrderID)
		requireMPBillPaid(t, bill, 3000, "won: only the refund stays out")
	}
}

func paymentJSON(bill *database.Bill, status, detail string, refunded float64) string {
	return fmt.Sprintf(`{"id":777,"status":%q,"status_detail":%q,"currency_id":"ARS","transaction_amount":50,"transaction_amount_refunded":%v,
		"external_reference":"bill_%d_business_%d","metadata":{"payverge_tracker_id":"mp_tracker_x"}}`,
		status, detail, refunded, bill.ID, bill.BusinessID)
}

func TestMercadoPagoPaymentChargebackLostAndWon(t *testing.T) {
	for _, win := range [][2]string{{"charged_back", "reimbursed"}, {"approved", "accredited"}} {
		t.Run(win[0], func(t *testing.T) {
			var body string
			bill := setupReturnedMoneyTest(t, &body, "mp_tracker_x")
			body = paymentJSON(bill, "approved", "accredited", 0)
			sendMercadoPagoNotice(t, bill, "payment.updated", "777")
			requireMPBillPaid(t, bill, 5000, "capture")

			body = paymentJSON(bill, "charged_back", "in_process", 0)
			for range 2 {
				sendMercadoPagoNotice(t, bill, "payment.updated", "777")
				requireMPBillPaid(t, bill, 0, "chargeback")
			}
			require.EqualValues(t, 1, refundReviewAlerts(t, bill))

			body = paymentJSON(bill, win[0], win[1], 0)
			for range 2 {
				sendMercadoPagoNotice(t, bill, "payment.updated", "777")
				requireMPBillPaid(t, bill, 5000, "won")
			}
			payment, err := database.GetPaymentByTxHash("plugin_777")
			require.NoError(t, err)
			require.Equal(t, database.PaymentStatusConfirmed, payment.Status)
		})
	}
}

// Before disputes were tracked by amount a chargeback reversed the whole payment.
func TestMercadoPagoWonChargebackOfOldReversalAlertsStaff(t *testing.T) {
	for _, win := range [][2]string{{"charged_back", "reimbursed"}, {"approved", "accredited"}} {
		t.Run(win[0], func(t *testing.T) {
			var body string
			bill := setupReturnedMoneyTest(t, &body, "mp_tracker_x")
			body = paymentJSON(bill, "approved", "accredited", 0)
			sendMercadoPagoNotice(t, bill, "payment.updated", "777")
			require.NoError(t, database.ReversePluginPayment("plugin_777"))
			body = paymentJSON(bill, win[0], win[1], 0)
			for range 2 {
				sendMercadoPagoNotice(t, bill, "payment.updated", "777")
				requireMPBillPaid(t, bill, 0, "nothing says how much to restore")
				require.EqualValues(t, 1, refundReviewAlerts(t, bill))
			}
		})
	}
}

// A won chargeback whose capture was never booked is money the venue holds.
func TestReconcileBooksWonMercadoPagoChargebackOnce(t *testing.T) {
	var body string
	bill := setupReturnedMoneyTest(t, &body, returnedMoneyOrderID)
	body = orderJSON(bill, "charged_back", "reimbursed", "")
	require.NoError(t, database.GetDB().Model(&database.AlternativePayment{}).Where("bill_id = ?", bill.ID).
		Update("created_at", time.Now().Add(-time.Hour)).Error)
	for range 2 {
		NewPluginHandlers(nil, nil).ReconcilePendingPluginPayments(t.Context(), 10)
		requireMPBillPaid(t, bill, 5000, "reconciled")
	}
}
