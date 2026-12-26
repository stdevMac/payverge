package handlers

import (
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
)

// The staff dialog first learns that guests hold shares, then may record the
// payment in their place.
func TestMarkAlternativePayment_ReleasesHeldSharesOnlyWhenAsked(t *testing.T) {
	f := newCounterVisitFixture(t, "release-held")
	for _, guest := range []string{"g1", "g2"} {
		_, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
			BillID: f.bill.ID, GuestSessionID: guest, Mode: database.BillSplitModeCustom,
			AmountCents: 1000, IdempotencyKey: guest, HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
		})
		require.NoError(t, err)
	}
	pay := func(body map[string]any) (int, string) {
		w := performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path, body)
		var answer struct {
			Code string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer))
		return w.Code, answer.Code
	}

	status, code := pay(map[string]any{"amount": "10.00", "payment_method": "cash"})
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "split_share_conflict", code)

	status, _ = pay(map[string]any{"amount": "10.00", "payment_method": "cash", "release_held_shares": true})
	require.Equal(t, http.StatusOK, status)
	var bill database.Bill
	require.NoError(t, database.GetDB().First(&bill, f.bill.ID).Error)
	require.Equal(t, int64(1000), bill.PaidAmount)
	var held int64
	require.NoError(t, database.GetDB().Model(&database.BillSplitShare{}).
		Where("bill_id = ? AND status = ?", f.bill.ID, database.BillSplitShareStatusHeld).Count(&held).Error)
	require.Zero(t, held)
}

// The same question comes up for a request that a guest sent to the counter
// before others held shares.
func TestMarkAlternativePayment_ConfirmsARequestInPlaceOfHeldSharesWhenAsked(t *testing.T) {
	f := newCounterVisitFixture(t, "release-held-request")
	request := &database.AlternativePayment{BillID: f.bill.ID, ParticipantAddr: "guest", Amount: 1000, BillAmountCents: 1000,
		PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, database.GetDB().Create(request).Error)
	require.NoError(t, database.GetDB().Create(&database.BillSplitShare{BillID: f.bill.ID, GuestSessionID: "g1", Mode: database.BillSplitModeCustom,
		AmountCents: f.bill.TotalAmount, Status: database.BillSplitShareStatusHeld}).Error)

	body := map[string]any{"amount": "10.00", "payment_method": "cash", "request_id": request.ID}
	w := performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path, body)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"split_share_conflict"`)
	body["release_held_shares"] = true
	w = performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path, body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestMarkAlternativePayment_TellsStaffAGuestIsPayingOnline(t *testing.T) {
	f := newCounterVisitFixture(t, "release-online")
	share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
		BillID: f.bill.ID, GuestSessionID: "g1", Mode: database.BillSplitModeCustom,
		AmountCents: 2000, IdempotencyKey: "g1", HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
		BillID: f.bill.ID, ParticipantAddr: "pi_1", ParticipantName: pluginTrackerParticipantName("stripe", &share.ID),
		Amount: 2000, BillAmountCents: 2000, PaymentMethod: "stripe", Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC(),
	}).Error)
	w := performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path,
		map[string]any{"amount": "10.00", "payment_method": "cash", "release_held_shares": true})
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), `"online_checkout_in_progress"`)

	// So does confirming the request the same guest sent to the counter, while a
	// USDC transfer for the share may be on its way.
	quote := persistTestCryptoQuote(t, f.bill.ID, "usdc", 2000, 20_000_001, time.Now())
	require.NoError(t, database.GetDB().Model(quote).Updates(map[string]any{"split_share_id": share.ID, "submitted_at": time.Now().UTC()}).Error)
	request := &database.AlternativePayment{
		BillID: f.bill.ID, ParticipantAddr: database.BillSplitAlternativePaymentParticipantAddr(share.ID),
		Amount: 2000, PaymentMethod: database.PaymentMethodCard, Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, database.GetDB().Create(request).Error)
	w = performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path,
		map[string]any{"amount": "20.00", "payment_method": "card", "request_id": request.ID})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"online_checkout_in_progress"`)
}

// A USDC payment that the bill has no room for is refused before the wallet opens.
func TestOpeningAWalletIsRefusedWithoutRoom(t *testing.T) {
	f := newPayerBindingFixture(t, "binding-room")
	require.NoError(t, database.GetDB().AutoMigrate(&database.Order{}, &database.BillHistoryEvent{}))
	f.router.POST("/guest/bill/:bill_token/crypto-quote/submitted", f.handler.ReportCryptoQuoteSubmitted)
	bill := createPaymentRegressionBill(t, f.business.ID, 100)
	open := func(q issuedBindingQuote, refused bool) (int, string) {
		w := performPaymentRegressionRequest(t, f.router, http.MethodPost, "/guest/bill/"+bill.PublicToken+"/crypto-quote/submitted",
			map[string]any{"quote_token": q.QuoteToken, "refused": refused})
		return w.Code, w.Body.String()
	}
	first, second := f.quote(bill, 60), f.quote(bill, 50)
	status, body := open(first, false)
	require.Equal(t, http.StatusNoContent, status, body)
	status, body = open(second, false)
	require.Equal(t, http.StatusConflict, status, body)
	require.Contains(t, body, `"online_checkout_in_progress"`)
	require.Contains(t, body, `"params":{"payment":"usdc"}`, "the page says how long that takes")
	w := performPaymentRegressionRequest(t, f.router, http.MethodPost, "/guest/bill/"+bill.PublicToken+"/crypto-quote", map[string]any{"amount_paid": 50})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"online_checkout_in_progress"`)

	status, body = open(first, true)
	require.Equal(t, http.StatusNoContent, status, body)
	status, body = open(second, false)
	require.Equal(t, http.StatusNoContent, status, body)
}

// openTestUSDC is a USDC payment for no share whose wallet a guest opened.
func openTestUSDC(t *testing.T, bill *database.Bill, cents int64) *database.CryptoPaymentQuote {
	t.Helper()
	quote := persistTestCryptoQuote(t, bill.ID, guestPaymentMethodUSDC, cents, cents*10_000+1, time.Now())
	require.NoError(t, database.GetDB().Model(quote).Update("submitted_at", time.Now().UTC()).Error)
	return quote
}

// A terminal or a QR code takes no money that a USDC payment needs.
func TestMercadoPagoChargesWaitForAUSDCPayment(t *testing.T) {
	for name, charge := range map[string]func(*PluginHandlers, *gin.Context){
		"point": (*PluginHandlers).ChargeMercadoPagoPoint, "qr": (*PluginHandlers).ChargeMercadoPagoQR,
	} {
		t.Run(name, func(t *testing.T) {
			business, _, _ := setupMercadoPagoPointHandlerTest(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				t.Errorf("Mercado Pago was asked for %s", r.URL.Path)
			}))
			require.NoError(t, database.GetDB().AutoMigrate(&database.BillHistoryEvent{}))
			bill := createPointTestBill(t, business.ID, 5000, 0)
			openTestUSDC(t, bill, 1000)

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "bill_id", Value: fmt.Sprint(bill.ID)}}
			c.Request = httptest.NewRequest(http.MethodPost, "/charge", strings.NewReader(`{"terminal_id":"NEWLAND_N950__T1"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			charge(NewPluginHandlers(nil, nil), c)
			require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), `"online_checkout_in_progress"`)
		})
	}
}
