//go:build integration_postgres

package handlers

import (
	"context"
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
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/guestsession"
	"github.com/stdevmac/payverge/backend/internal/plugins"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// stubCheckoutProvider hands out a new checkout per request. pay makes one
// captured, so the webhook and the sweep both find the money.
type stubCheckoutProvider struct {
	*testPaymentPlugin
	mu      sync.Mutex
	opened  int
	paid    map[string]*plugins.WebhookResponse
	refunds []string
}

func (p *stubCheckoutProvider) CreateBillPayment(_ uint, billID uint, _ int64, _ string, _ map[string]interface{}) (*plugins.PaymentResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened++
	return &plugins.PaymentResponse{PaymentID: fmt.Sprintf("%s-%d-%d", p.name, billID, p.opened), Status: "pending", Metadata: map[string]interface{}{}}, nil
}

func (p *stubCheckoutProvider) pay(checkoutID string, billID uint, cents int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paid[checkoutID] = &plugins.WebhookResponse{
		Success: true, Status: "completed", PaymentID: "CAP-" + checkoutID, BillID: billID, Amount: cents, Currency: "USD",
		Metadata: map[string]interface{}{"provider_tracker_id": checkoutID},
	}
}

func (p *stubCheckoutProvider) ReconcilePayment(_ uint, _ uint, checkoutID string) (*plugins.WebhookResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if response := p.paid[checkoutID]; response != nil {
		copied := *response
		return &copied, nil
	}
	return &plugins.WebhookResponse{PaymentID: checkoutID, Status: "pending", Success: true}, nil
}

func (p *stubCheckoutProvider) HandleWebhook(_ uint, body []byte, _ map[string]string) (*plugins.WebhookResponse, error) {
	var event struct {
		Checkout string `json:"checkout"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return nil, err
	}
	return p.ReconcilePayment(0, 0, event.Checkout)
}

func (p *stubCheckoutProvider) RefundPayment(_ uint, paymentID string, _ int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refunds = append(p.refunds, paymentID)
	return nil
}

// openCheckoutVenue is a USD restaurant that takes PayPal, Stripe, USDC and cash.
type openCheckoutVenue struct {
	db        *gorm.DB
	business  *database.Business
	router    *gin.Engine
	providers map[string]*stubCheckoutProvider
	seq       int
}

func newOpenCheckoutVenue(t *testing.T) *openCheckoutVenue {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("CRYPTO_QUOTE_SECRET", "quote-test-secret")
	pg, err := genesisdb.Start(context.Background())
	require.NoError(t, err)
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	server.InitializeRBAC(database.GetDBWrapper())
	t.Cleanup(func() { database.SetTestDB(previous); _ = pg.Terminate(context.Background()) })

	v := &openCheckoutVenue{db: pg.DB, providers: map[string]*stubCheckoutProvider{}}
	v.business = &database.Business{
		BusinessId: "open-checkouts", Name: "Open Checkouts", OwnerAddress: "0xowner", IsActive: true,
		SettlementAddr: "0x1111111111111111111111111111111111111111", TippingAddr: "0x2222222222222222222222222222222222222222",
		DefaultCurrency: "USD", Timezone: "UTC",
	}
	require.NoError(t, pg.DB.Create(v.business).Error)
	require.NoError(t, pg.DB.Create(&database.CashRegisterSession{
		BusinessID: v.business.ID, Status: database.CashRegisterSessionStatusOpen, OpenedAt: time.Now(),
	}).Error)
	for _, name := range []string{"paypal", "stripe", "usdc_payment"} {
		row := database.Plugin{Name: name, DisplayName: name, Category: database.PluginCategoryPayment, IsActive: true}
		require.NoError(t, pg.DB.Where("name = ?", name).FirstOrCreate(&row).Error)
		require.NoError(t, database.EnableBusinessPlugin(v.business.ID, row.ID, map[string]interface{}{"webhook_secret": "whsec", "webhook_id": "wh"}))
		if name != "usdc_payment" {
			v.providers[name] = &stubCheckoutProvider{
				testPaymentPlugin: &testPaymentPlugin{name: name, verifySignature: true}, paid: map[string]*plugins.WebhookResponse{},
			}
			registerTestPlugin(t, v.providers[name])
		}
	}
	supported := guestBillPaymentPluginSupported
	guestBillPaymentPluginSupported = func(name string) bool { return v.providers[name] != nil }
	t.Cleanup(func() { guestBillPaymentPluginSupported = supported })

	payments := NewPaymentHandler(database.GetDBWrapper(), nil, &mockGuestPaymentVerifier{}, services.NewExchangeRateService(database.GetDBWrapper()))
	v.router = gin.New()
	guest := v.router.Group("/guest/bill/:bill_token")
	guest.POST("/request-alternative-payment", payments.RequestAlternativePayment)
	guest.POST("/crypto-quote", payments.IssueCryptoQuote)
	guest.POST("/plugin-payment", NewPluginHandlers(nil, nil).CreatePluginPayment)
	guest.POST("/split/holds", NewSplittingHandler(database.GetDBWrapper()).CreateSplitHold)
	v.router.POST("/bills/:bill_id/alternative-payment", func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", v.business.OwnerAddress)
	}, payments.MarkAlternativePayment)
	return v
}

func (v *openCheckoutVenue) bill(t *testing.T, cents int64) *database.Bill {
	t.Helper()
	v.seq++
	table := &database.Table{BusinessID: v.business.ID, TableCode: fmt.Sprintf("OC-%d", v.seq), Name: "T", IsActive: true}
	require.NoError(t, v.db.Create(table).Error)
	bill := &database.Bill{
		BusinessID: v.business.ID, TableID: table.ID, BillNumber: fmt.Sprintf("OC-%d", v.seq), Status: database.BillStatusOpen, Items: "[]",
		Subtotal: cents, TotalAmount: cents, SettlementAddr: v.business.SettlementAddr, TippingAddr: v.business.TippingAddr,
	}
	require.NoError(t, v.db.Create(bill).Error)
	return bill
}

// post sends body as guest ("" for the owner). It is safe to call in parallel.
func (v *openCheckoutVenue) post(guest, path string, body map[string]any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", guestsession.NewID())
	if guest != "" {
		req.AddCookie(&http.Cookie{Name: guestSplitSessionCookie, Value: guest + "." + guestsession.Sign(guest)})
	}
	w := httptest.NewRecorder()
	v.router.ServeHTTP(w, req)
	return w
}

func dollars(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }

func (v *openCheckoutVenue) cash(guest string, bill *database.Bill, cents int64, share *uint) *httptest.ResponseRecorder {
	body := map[string]any{"amount": dollars(cents), "payment_method": "cash"}
	if share != nil {
		body["split_share_id"] = *share
	}
	return v.post(guest, "/guest/bill/"+bill.PublicToken+"/request-alternative-payment", body)
}

func (v *openCheckoutVenue) quote(guest string, bill *database.Bill, cents int64, share *uint) *httptest.ResponseRecorder {
	body := map[string]any{"amount_paid": float64(cents) / 100, "payment_method": "usdc_payment"}
	if share != nil {
		body["split_share_id"] = *share
	}
	return v.post(guest, "/guest/bill/"+bill.PublicToken+"/crypto-quote", body)
}

func (v *openCheckoutVenue) hold(guest string, bill *database.Bill, cents int64) *httptest.ResponseRecorder {
	return v.post(guest, "/guest/bill/"+bill.PublicToken+"/split/holds", map[string]any{"mode": "custom", "amount": dollars(cents)})
}

func (v *openCheckoutVenue) mustHold(t *testing.T, guest string, bill *database.Bill, cents int64) *uint {
	t.Helper()
	w := v.hold(guest, bill, cents)
	require.Less(t, w.Code, 300, w.Body.String())
	var share database.BillSplitShare
	require.NoError(t, v.db.Where("bill_id = ? AND guest_session_id = ?", bill.ID, guest).Last(&share).Error)
	require.Equal(t, cents, share.AmountCents)
	return &share.ID
}

func (v *openCheckoutVenue) cashRequests(t *testing.T, bill *database.Bill) (count int64) {
	t.Helper()
	require.NoError(t, v.db.Model(&database.AlternativePayment{}).
		Where("bill_id = ? AND payment_method = 'cash'", bill.ID).Count(&count).Error)
	return count
}

// confirmCash is staff taking the cash for the bill's request at the counter.
func (v *openCheckoutVenue) confirmCash(t *testing.T, bill *database.Bill) *httptest.ResponseRecorder {
	t.Helper()
	var request database.AlternativePayment
	require.NoError(t, v.db.Where("bill_id = ? AND payment_method = 'cash'", bill.ID).First(&request).Error)
	return v.post("", fmt.Sprintf("/bills/%d/alternative-payment", bill.ID), map[string]any{
		"request_id": request.ID, "amount": dollars(request.Amount), "payment_method": "cash", "business_confirmation": true,
	})
}

// checkout opens a provider checkout for the whole balance, or for share.
func (v *openCheckoutVenue) checkout(t *testing.T, guest, provider string, bill *database.Bill, tip int64, share *uint) string {
	t.Helper()
	body := map[string]any{"plugin_id": provider, "amount": 1, "currency": "USD", "tip_amount": float64(tip) / 100}
	if share != nil {
		body["metadata"] = map[string]any{"split_share_id": *share}
	}
	w := v.post(guest, "/guest/bill/"+bill.PublicToken+"/plugin-payment", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created struct {
		PaymentID string `json:"payment_id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	return created.PaymentID
}

func (v *openCheckoutVenue) age(t *testing.T, checkoutID string, by time.Duration) {
	t.Helper()
	at := time.Now().Add(-by)
	result := v.db.Model(&database.AlternativePayment{}).Where("participant_addr = ?", checkoutID).
		UpdateColumns(map[string]any{"created_at": at, "updated_at": at})
	require.NoError(t, result.Error)
	require.EqualValues(t, 1, result.RowsAffected)
}

func (v *openCheckoutVenue) webhook(provider, checkoutID string, billID uint) int {
	event := map[string]any{"id": "evt-" + guestsession.NewID(), "checkout": checkoutID}
	if provider == "stripe" {
		event["type"] = "checkout.session.completed"
		event["data"] = map[string]any{"object": map[string]any{"metadata": map[string]any{
			"bill_id": fmt.Sprint(billID), "business_id": fmt.Sprint(v.business.ID),
		}}}
	} else {
		event["event_type"] = "PAYMENT.CAPTURE.COMPLETED"
		event["resource"] = map[string]any{"custom_id": fmt.Sprintf("bill_%d_business_%d", billID, v.business.ID)}
	}
	raw, _ := json.Marshal(event)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(raw)))
	c.Request.Header.Set("Stripe-Signature", "stub")
	c.Request.Header.Set("Paypal-Transmission-Sig", "stub")
	NewPluginHandlers(nil, nil).handlePaymentWebhook(c, provider)
	return w.Code
}

func (v *openCheckoutVenue) sweep() {
	NewPluginHandlers(nil, nil).ReconcilePendingPluginPayments(context.Background(), 50)
}

func (v *openCheckoutVenue) requirePaid(t *testing.T, bill *database.Bill, status database.BillStatus, cents int64) {
	t.Helper()
	var got database.Bill
	require.NoError(t, v.db.First(&got, bill.ID).Error)
	require.Equal(t, status, got.Status)
	require.Equal(t, cents, got.PaidAmount)
}

func eachProvider(t *testing.T, run func(t *testing.T, provider string)) {
	for _, provider := range []string{"paypal", "stripe"} {
		t.Run(provider, func(t *testing.T) { run(t, provider) })
	}
}

func requireAccepted(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Less(t, w.Code, 300, w.Body.String())
}

func requireRefused(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
}

func requireCode(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()
	requireRefused(t, w)
	require.Contains(t, w.Body.String(), `"code":"`+code+`"`)
}

// The checkout of a held share is the share: it must not take the other half of
// the bill away from the rest of the table.
func TestCheckoutOfHeldShareLeavesTheRestPayable(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	eachProvider(t, func(t *testing.T, provider string) {
		t.Run("other guest pays a held share", func(t *testing.T) {
			bill := v.bill(t, 10000)
			ana, ben := v.mustHold(t, "ana", bill, 5000), v.mustHold(t, "ben", bill, 5000)
			v.checkout(t, "ana", provider, bill, 700, ana)
			requireAccepted(t, v.quote("ben", bill, 5000, ben))
			requireAccepted(t, v.cash("ben", bill, 5000, ben))
		})
		t.Run("other guest pays without a share", func(t *testing.T) {
			bill := v.bill(t, 10000)
			v.checkout(t, "ana", provider, bill, 0, v.mustHold(t, "ana", bill, 5000))
			requireRefused(t, v.quote("ben", bill, 5001, nil))
			requireAccepted(t, v.quote("ben", bill, 5000, nil))
			requireRefused(t, v.cash("ben", bill, 5001, nil))
			requireAccepted(t, v.cash("ben", bill, 5000, nil))
			requireRefused(t, v.cash("cleo", bill, 1, nil))
			requireRefused(t, v.quote("cleo", bill, 1, nil))
			requireRefused(t, v.hold("cleo", bill, 1))
		})
		t.Run("other guest holds the other half", func(t *testing.T) {
			bill := v.bill(t, 10000)
			v.checkout(t, "ana", provider, bill, 0, v.mustHold(t, "ana", bill, 5000))
			v.mustHold(t, "ben", bill, 5000)
		})
		t.Run("the same guest switches the share to USDC or the counter", func(t *testing.T) {
			bill := v.bill(t, 10000)
			ana := v.mustHold(t, "ana", bill, 5000)
			v.mustHold(t, "ben", bill, 5000)
			v.checkout(t, "ana", provider, bill, 0, ana)
			requireAccepted(t, v.quote("ana", bill, 5000, ana))
			requireAccepted(t, v.cash("ana", bill, 5000, ana))
		})
	})
}

func TestOpenCheckoutReservesOnlyBrieflyAndNeverAgainstItsOwnGuest(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	eachProvider(t, func(t *testing.T, provider string) {
		methods := map[string]func(string, *database.Bill) *httptest.ResponseRecorder{
			"counter": func(guest string, bill *database.Bill) *httptest.ResponseRecorder {
				return v.cash(guest, bill, 10000, nil)
			},
			"usdc": func(guest string, bill *database.Bill) *httptest.ResponseRecorder {
				return v.quote(guest, bill, 10000, nil)
			},
			"split": func(guest string, bill *database.Bill) *httptest.ResponseRecorder { return v.hold(guest, bill, 10000) },
		}
		for name, start := range methods {
			t.Run(name, func(t *testing.T) {
				bill := v.bill(t, 10000)
				checkout := v.checkout(t, "ana", provider, bill, 1000, nil)
				refused := start("ben", bill)
				requireRefused(t, refused)
				if name == "counter" {
					requireCode(t, refused, "online_checkout_in_progress")
					require.NotContains(t, refused.Body.String(), "usdc", "a card checkout is over sooner")
					require.Zero(t, v.cashRequests(t, bill), "nobody was told, so nothing may say so")
				}
				requireAccepted(t, start("ana", bill))

				bill = v.bill(t, 10000)
				checkout = v.checkout(t, "ana", provider, bill, 1000, nil)
				v.age(t, checkout, 6*time.Minute)
				requireAccepted(t, start("ben", bill))
			})
		}
	})
}

// A guest at the counter is told that staff know only when staff do know.
func TestRefusedCounterRequestSaysWhatBlocksIt(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	const online, atCounter, tooMuch = "online_checkout_in_progress", "payment_request_pending", "bill_not_payable"

	bill := v.bill(t, 10000)
	requireAccepted(t, v.cash("ben", bill, 4000, nil))
	v.checkout(t, "ana", "paypal", bill, 0, nil)
	requireCode(t, v.cash("cleo", bill, 6000, nil), online)
	requireCode(t, v.cash("cleo", bill, 10000, nil), online)

	bill = v.bill(t, 10000)
	v.checkout(t, "ana", "paypal", bill, 0, nil)
	requireAccepted(t, v.cash("ana", bill, 10000, nil))
	requireCode(t, v.cash("ben", bill, 10000, nil), atCounter)

	bill = v.bill(t, 10000)
	v.checkout(t, "ana", "paypal", bill, 0, nil)
	require.NoError(t, v.db.Model(bill).Updates(map[string]any{"subtotal": 12000, "total_amount": 12000}).Error)
	requireCode(t, v.cash("ben", bill, 12000, nil), online)
	requireCode(t, v.cash("ben", bill, 12001, nil), tooMuch)
}

// The cancel link of an old PayPal page can be opened after the guest chose to
// pay the share another way. It may not take the share away from that payment.
func TestPayPalCancelKeepsShareThatIsPaidAnotherWay(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	start := func(t *testing.T) (*database.Bill, *uint, string) {
		bill := v.bill(t, 10000)
		share := v.mustHold(t, "ana", bill, 5000)
		return bill, share, v.checkout(t, "ana", "paypal", bill, 0, share)
	}
	cancel := func(t *testing.T, bill *database.Bill, checkout string, want database.BillSplitShareStatus, share *uint) {
		t.Helper()
		callPayPalCancel(t, bill.ID, checkout)
		require.Equal(t, database.AltPaymentStatusCancelled, trackerStatus(t, checkout))
		require.Equal(t, want, shareStatus(t, *share))
	}

	t.Run("at the counter", func(t *testing.T) {
		bill, share, checkout := start(t)
		requireAccepted(t, v.cash("ana", bill, 5000, share))
		cancel(t, bill, checkout, database.BillSplitShareStatusHeld, share)
		requireAccepted(t, v.confirmCash(t, bill))
		v.requirePaid(t, bill, database.BillStatusPartial, 5000)
		require.Equal(t, database.BillSplitShareStatusSettled, shareStatus(t, *share))
	})
	t.Run("at the counter, asked before the checkout", func(t *testing.T) {
		bill := v.bill(t, 10000)
		share := v.mustHold(t, "ana", bill, 5000)
		requireAccepted(t, v.cash("ana", bill, 5000, share))
		checkout := v.checkout(t, "ana", "paypal", bill, 0, share)
		cancel(t, bill, checkout, database.BillSplitShareStatusHeld, share)
		requireAccepted(t, v.confirmCash(t, bill))
	})
	t.Run("in USDC", func(t *testing.T) {
		bill, share, checkout := start(t)
		requireAccepted(t, v.quote("ana", bill, 5000, share))
		cancel(t, bill, checkout, database.BillSplitShareStatusHeld, share)
		_, _, _, err := database.SettleBillSplitShare(database.SettleBillSplitShareInput{
			ShareID: *share, GuestSessionID: "ana", Tender: "crypto", IdempotencyKey: "usdc-after-cancel",
			PayerAddr: "0x3333333333333333333333333333333333333333", TxHash: "0x" + strings.Repeat("ab", 32),
		})
		require.NoError(t, err)
		v.requirePaid(t, bill, database.BillStatusPartial, 5000)
	})
	t.Run("only another guest pays in USDC", func(t *testing.T) {
		bill, share, checkout := start(t)
		requireAccepted(t, v.quote("ben", bill, 5000, nil))
		cancel(t, bill, checkout, database.BillSplitShareStatusReleased, share)
	})
	t.Run("another checkout was refused", func(t *testing.T) {
		bill, share, checkout := start(t)
		requireRefused(t, v.post("ana", "/guest/bill/"+bill.PublicToken+"/plugin-payment", map[string]any{
			"plugin_id": "stripe", "amount": 1, "currency": "USD", "metadata": map[string]any{"split_share_id": *share},
		}))
		cancel(t, bill, checkout, database.BillSplitShareStatusReleased, share)
	})
}

// Someone orders more while a tipped checkout is open: the new part of the bill
// is free, whatever the tip was.
func TestOpenCheckoutTipDoesNotReserveTheBill(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	eachProvider(t, func(t *testing.T, provider string) {
		bill := v.bill(t, 10000)
		v.checkout(t, "ana", provider, bill, 1000, nil)
		require.NoError(t, v.db.Model(bill).Updates(map[string]any{"subtotal": 12000, "total_amount": 12000}).Error)
		requireRefused(t, v.quote("ben", bill, 2001, nil))
		requireAccepted(t, v.quote("ben", bill, 2000, nil))
		requireRefused(t, v.cash("ben", bill, 2001, nil))
		requireAccepted(t, v.cash("ben", bill, 2000, nil))
	})
}

// The guest left a checkout open, paid (part of) the bill another way and then
// completed the checkout after all. The money is recorded when it still fits and
// returned with an alert when it does not, once, however the news arrives.
func TestLateCheckoutIsRecordedOrReturned(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	eachProvider(t, func(t *testing.T, provider string) {
		stub := v.providers[provider]
		arrivals := map[string]func(t *testing.T, checkout string, bill *database.Bill){
			"webhook": func(t *testing.T, checkout string, bill *database.Bill) {
				require.Equal(t, http.StatusOK, v.webhook(provider, checkout, bill.ID))
			},
			"sweep": func(t *testing.T, _ string, _ *database.Bill) { v.sweep() },
		}
		for name, arrive := range arrivals {
			for _, tc := range []struct {
				name   string
				paid   int64
				status database.BillStatus
			}{
				{"bill paid at the counter", 10000, database.BillStatusPaid},
				{"part paid at the counter", 4000, database.BillStatusPartial},
			} {
				t.Run(name+"/"+tc.name, func(t *testing.T) {
					bill := v.bill(t, 10000)
					checkout := v.checkout(t, "ana", provider, bill, 0, nil)
					requireAccepted(t, v.cash("ana", bill, tc.paid, nil))
					requireAccepted(t, v.confirmCash(t, bill))
					v.requirePaid(t, bill, tc.status, tc.paid)

					alerts := countRefundReviewAlerts(t, v.business.ID)
					stub.refunds = nil
					v.age(t, checkout, time.Hour)
					stub.pay(checkout, bill.ID, 10000)
					arrive(t, checkout, bill)

					v.requirePaid(t, bill, tc.status, tc.paid)
					require.Equal(t, []string{"CAP-" + checkout}, stub.refunds)
					require.Equal(t, alerts+1, countRefundReviewAlerts(t, v.business.ID))
					require.Zero(t, billPaymentCount(t, bill.ID))

					v.sweep()
					require.Len(t, stub.refunds, 1, "the sweep must not return it again")
				})
			}
			t.Run(name+"/before the counter request is confirmed", func(t *testing.T) {
				bill := v.bill(t, 10000)
				checkout := v.checkout(t, "ana", provider, bill, 500, nil)
				requireAccepted(t, v.cash("ana", bill, 10000, nil))
				stub.refunds = nil
				v.age(t, checkout, time.Hour)
				stub.pay(checkout, bill.ID, 10500)
				arrive(t, checkout, bill)
				v.requirePaid(t, bill, database.BillStatusPaid, 10000)
				refused := v.confirmCash(t, bill)
				requireRefused(t, refused)
				require.Contains(t, refused.Body.String(), "Bill is not open for payment")
				v.requirePaid(t, bill, database.BillStatusPaid, 10000)
				v.sweep()
				require.Empty(t, stub.refunds)
				require.EqualValues(t, 1, billPaymentCount(t, bill.ID))
			})
		}
		t.Run("a share paid at the counter first", func(t *testing.T) {
			bill := v.bill(t, 10000)
			share := v.mustHold(t, "ana", bill, 5000)
			checkout := v.checkout(t, "ana", provider, bill, 0, share)
			requireAccepted(t, v.cash("ana", bill, 5000, share))
			requireAccepted(t, v.confirmCash(t, bill))
			stub.refunds = nil
			stub.pay(checkout, bill.ID, 5000)
			require.Equal(t, http.StatusOK, v.webhook(provider, checkout, bill.ID))
			v.requirePaid(t, bill, database.BillStatusPartial, 5000)
			require.Equal(t, []string{"CAP-" + checkout}, stub.refunds)
		})
		// A new request at the counter tidies up old requests. It must not take a
		// provider checkout out of the sweep, which may be the only one to learn
		// that the guest paid it.
		t.Run("day-old checkout stays in the sweep", func(t *testing.T) {
			bill := v.bill(t, 10000)
			checkout := v.checkout(t, "ana", provider, bill, 0, nil)
			v.age(t, checkout, 25*time.Hour)
			requireAccepted(t, v.cash("ben", bill, 4000, nil))
			stub.pay(checkout, bill.ID, 10000)
			v.sweep()
			v.requirePaid(t, bill, database.BillStatusPaid, 10000)
		})
	})
}

// Guests of one table press different buttons at the same moment, next to a
// checkout that no longer counts: together they may not reserve more than is due.
func TestConcurrentStartsNextToOpenCheckoutNeverOverReserve(t *testing.T) {
	v := newOpenCheckoutVenue(t)
	eachProvider(t, func(t *testing.T, provider string) {
		for _, aged := range []bool{true, false} {
			for round := 0; round < 15; round++ {
				bill := v.bill(t, 10000)
				checkout := v.checkout(t, "ana", provider, bill, 1000, nil)
				if aged {
					v.age(t, checkout, 6*time.Minute)
				}
				starts := []func() *httptest.ResponseRecorder{
					func() *httptest.ResponseRecorder { return v.cash("ana", bill, 7000, nil) },
					func() *httptest.ResponseRecorder { return v.cash("ben", bill, 7000, nil) },
					func() *httptest.ResponseRecorder { return v.hold("ana", bill, 7000) },
					func() *httptest.ResponseRecorder { return v.hold("cleo", bill, 7000) },
				}
				codes := make([]int, len(starts))
				var wg sync.WaitGroup
				gate := make(chan struct{})
				for i, start := range starts {
					wg.Add(1)
					go func() { defer wg.Done(); <-gate; codes[i] = start().Code }()
				}
				close(gate)
				wg.Wait()

				var reserved int64
				require.NoError(t, v.db.Raw(`SELECT
					COALESCE((SELECT SUM(amount) FROM alternative_payments WHERE bill_id = ? AND status = 'pending' AND payment_method = 'cash'), 0)
					+ COALESCE((SELECT SUM(amount_cents) FROM bill_split_shares WHERE bill_id = ? AND status = 'held'), 0)`,
					bill.ID, bill.ID).Scan(&reserved).Error)
				require.LessOrEqual(t, reserved, int64(10000), "codes %v", codes)
				require.GreaterOrEqual(t, reserved, int64(7000), "someone must get through: codes %v", codes)
				if !aged {
					require.GreaterOrEqual(t, codes[1], 400, "ben must wait for ana's checkout")
					require.GreaterOrEqual(t, codes[3], 400, "cleo must wait for ana's checkout")
				}
			}
		}
	})
}
