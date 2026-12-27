package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

// A guest with an old page cannot start a card checkout on a bill that ended,
// not even for a share they hold.
func TestCreatePluginPayment_RefusesABillThatEnded(t *testing.T) {
	setupPaymentRegressionDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Plugin{}, &database.BusinessPlugin{}, &database.AlternativePayment{}, &database.BillSplitShare{}))
	business := createPaymentRegressionBusiness(t, "ended-checkout", nil, "")
	const name = "endedpay"
	record := &database.Plugin{Name: name, DisplayName: name, Category: database.PluginCategoryPayment, IsActive: true}
	require.NoError(t, database.GetDB().Create(record).Error)
	require.NoError(t, database.EnableBusinessPlugin(business.ID, record.ID, map[string]interface{}{"mode": "test"}))
	supported := guestBillPaymentPluginSupported
	t.Cleanup(func() { guestBillPaymentPluginSupported = supported })
	guestBillPaymentPluginSupported = func(p string) bool { return p == name }
	router := gin.New()
	router.POST("/guest/bill/:bill_token/plugin-payment", NewPluginHandlers(nil, nil).CreatePluginPayment)

	for _, tc := range []struct {
		status database.BillStatus
		want   int
	}{
		{database.BillStatusVoided, http.StatusConflict},
		{database.BillStatusClosed, http.StatusConflict},
		{database.BillStatusPaid, http.StatusConflict},
		{database.BillStatusPartial, http.StatusCreated},
	} {
		for _, withShare := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s share=%t", tc.status, withShare), func(t *testing.T) {
				provider := &testPaymentPlugin{name: name}
				plugins.GlobalRegistry.RegisterPlugin(provider)
				bill := createPaymentRegressionBill(t, business.ID, 100)
				share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
					BillID: bill.ID, GuestSessionID: "guest-1", Mode: database.BillSplitModeCustom,
					AmountCents: 2500, HoldTTL: 5 * time.Minute, Now: time.Now().UTC(),
				})
				require.NoError(t, err)
				held := *share.HoldExpiresAt
				require.NoError(t, database.GetDB().Model(bill).Update("status", tc.status).Error)

				body := map[string]any{"plugin_id": name, "amount": 100, "currency": "USD"}
				if withShare {
					body["metadata"] = map[string]any{"split_share_id": share.ID}
				}
				w := performPaymentRegressionRequestWithGuestSession(t, router, http.MethodPost,
					"/guest/bill/"+bill.PublicToken+"/plugin-payment", body, "guest-1")
				want := tc.want
				if !withShare {
					want = http.StatusConflict // all of the bill, while a share of it is held
				}
				require.Equal(t, want, w.Code, w.Body.String())
				require.NoError(t, database.GetDB().First(share, share.ID).Error)
				if want == http.StatusConflict {
					require.Zero(t, provider.lastBillID, "the provider is not called")
					require.True(t, share.HoldExpiresAt.Equal(held), "the hold is not extended")
				} else {
					require.Equal(t, bill.ID, provider.lastBillID)
				}
			})
		}
	}
}

func TestReportCryptoQuoteSubmitted(t *testing.T) {
	t.Setenv("CRYPTO_QUOTE_SECRET", "quote-test-secret")
	setupPaymentRegressionDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := createPaymentRegressionBusiness(t, "quote-submitted", nil, "")
	bill := createPaymentRegressionBill(t, business.ID, 50)
	other := createPaymentRegressionBill(t, business.ID, 50)
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, &mockGuestPaymentVerifier{}, services.NewExchangeRateService(database.GetDBWrapper()))
	router := gin.New()
	router.POST("/guest/bill/:bill_token/crypto-quote", handler.IssueCryptoQuote)
	router.POST("/guest/bill/:bill_token/crypto-quote/submitted", handler.ReportCryptoQuoteSubmitted)
	post := func(b *database.Bill, path string, body map[string]any, want int) []byte {
		t.Helper()
		w := performPaymentRegressionRequest(t, router, http.MethodPost, "/guest/bill/"+b.PublicToken+path, body)
		require.Equal(t, want, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	var quote cryptoQuoteResponse
	require.NoError(t, json.Unmarshal(post(bill, "/crypto-quote", map[string]any{"amount_paid": 50}, http.StatusOK), &quote))
	submitted := func() bool {
		stored, err := database.GetCryptoPaymentQuote(quote.QuoteID)
		require.NoError(t, err)
		return stored.SubmittedAt != nil
	}

	const path = "/crypto-quote/submitted"
	post(bill, path, map[string]any{"quote_token": quote.QuoteToken + "0"}, http.StatusBadRequest)
	post(other, path, map[string]any{"quote_token": quote.QuoteToken}, http.StatusBadRequest)
	require.False(t, submitted())
	post(bill, path, map[string]any{"quote_token": quote.QuoteToken}, http.StatusNoContent)
	require.True(t, submitted())
	post(bill, path, map[string]any{"quote_token": quote.QuoteToken, "refused": true}, http.StatusNoContent)
	require.False(t, submitted())

	createRegressionDeliveryOrder(t, business.ID, bill.ID, database.DeliveryStatusCancelled, nil)
	require.Contains(t, string(post(bill, path, map[string]any{"quote_token": quote.QuoteToken}, http.StatusConflict)), "bill_not_payable")
	require.NoError(t, database.GetDB().Where("bill_id = ?", bill.ID).Delete(&database.DeliveryOrder{}).Error)
	require.NoError(t, database.GetDB().Model(bill).Update("status", database.BillStatusVoided).Error)
	require.Contains(t, string(post(bill, path, map[string]any{"quote_token": quote.QuoteToken}, http.StatusConflict)), "bill_not_payable")
}

func TestVoidBillHandlerWithGuestsPaying(t *testing.T) {
	setupPaymentRegressionDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Order{}, &database.AlternativePayment{}, &database.CryptoPaymentQuote{},
		&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := createPaymentRegressionBusiness(t, "void-guests-paying", nil, "")
	bill := createPaymentRegressionBill(t, business.ID, 50)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", business.OwnerAddress)
	})
	router.POST("/inside/bills/:bill_id/void", NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil).VoidBill)
	void := func() *httptest.ResponseRecorder {
		return performPaymentRegressionRequest(t, router, http.MethodPost, fmt.Sprintf("/inside/bills/%d/void", bill.ID), map[string]any{"reason": "guest left"})
	}

	request := &database.AlternativePayment{BillID: bill.ID, ParticipantAddr: "guest", Amount: 5000, PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusPending}
	require.NoError(t, database.GetDB().Create(request).Error)
	require.NoError(t, operational_alerts.NewService(database.GetDB()).CreatePaymentRequestedAlertForResource(
		t.Context(), *bill, database.OperationalAlertResourceTypeAltPayment, request.ID, nil))
	_, err := database.IssueCryptoPaymentQuote(database.IssueCryptoPaymentQuoteInput{
		BillID: bill.ID, BusinessID: business.ID, SettlementAddress: "0x1111111111111111111111111111111111111111", ChainID: 8453,
		PaymentMethod: "usdc_payment", BaseMicrounits: 1_000_000, IssuedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)

	w := void()
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "bill_void_payment_in_progress")

	require.NoError(t, database.GetDB().Where("bill_id = ?", bill.ID).Delete(&database.CryptoPaymentQuote{}).Error)
	require.Equal(t, http.StatusOK, void().Code)
	var alert database.OperationalAlert
	require.NoError(t, database.GetDB().Where("alert_type = ?", database.OperationalAlertTypePaymentRequested).First(&alert).Error)
	require.Equal(t, database.OperationalAlertStatusResolved, alert.Status)
}
