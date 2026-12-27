package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func callPayPalCancel(t *testing.T, billID uint, orderID string) *url.URL {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/paypal/cancel?bill_id=%d&token=%s", billID, orderID), nil)
	NewPluginHandlers(nil, nil).HandlePayPalCancel(c)
	require.Equal(t, http.StatusFound, w.Code)
	location, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	return location
}

func seedPluginTracker(t testing.TB, billID uint, method, addr, name string, status database.AlternativePaymentStatus) {
	t.Helper()
	require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
		BillID: billID, ParticipantAddr: addr, ParticipantName: name, Amount: 2500,
		PaymentMethod: database.AlternativePaymentMethod(method), Status: status,
	}).Error)
}

// The callbacks are public and bill ids are sequential: only the id of a checkout
// this server started for the bill may turn one into its guest token or its
// delivery number.
func TestPluginReturnRedirect_NeedsCheckoutProofForGuestCapabilities(t *testing.T) {
	setupHandlerTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Table{}, &database.Bill{}, &database.DeliveryOrder{}, &database.AlternativePayment{}, &database.Plugin{}, &database.BusinessPlugin{}))
	business := createTestBusiness(t)
	table := &database.Table{BusinessID: business.ID, TableCode: "PROOF-1", Name: "Patio"}
	require.NoError(t, database.GetDB().Create(table).Error)
	tableBill := createTestBillForBiz(t, business.ID)
	require.NoError(t, database.GetDB().Model(tableBill).Update("table_id", table.ID).Error)
	deliveryBill := createTestBillForBiz(t, business.ID)
	require.NoError(t, database.GetDB().Model(deliveryBill).Update("table_id", 0).Error)
	require.NoError(t, database.GetDB().Create(&database.DeliveryOrder{
		BusinessID: business.ID, BillID: deliveryBill.ID, DeliveryNumber: "DEL-SECRET", DeliveryType: "delivery",
		CustomerName: "Ana", CustomerPhone: "+100",
	}).Error)
	otherBill := createTestBillForBiz(t, business.ID)
	seedPluginTracker(t, otherBill.ID, "paypal", "ORDER-OTHER", "paypal", database.AltPaymentStatusPending)
	seedPluginTracker(t, otherBill.ID, "mercadopago", "mp_tracker_other", "mercadopago", database.AltPaymentStatusPending)
	for i, bill := range []*database.Bill{tableBill, deliveryBill} {
		seedPluginTracker(t, bill.ID, "paypal", fmt.Sprintf("CAPTURE-%d", i),
			fmt.Sprintf("paypal|provider_tracker_id=ORDER-%d", i), database.AltPaymentStatusConfirmed)
		seedPluginTracker(t, bill.ID, "mercadopago", fmt.Sprintf("mp_tracker_%d", i), "mercadopago", database.AltPaymentStatusPending)
		seedPluginTracker(t, bill.ID, "mercadopago", fmt.Sprintf("55500%d", i), "mercadopago", database.AltPaymentStatusConfirmed)
	}

	h := NewPluginHandlers(nil, nil)
	redirect := func(handle gin.HandlerFunc, billID uint, query string) *url.URL {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/callback?bill_id=%d%s", billID, query), nil)
		handle(c)
		require.Equal(t, http.StatusFound, w.Code)
		location, err := url.Parse(w.Header().Get("Location"))
		require.NoError(t, err)
		return location
	}

	for name, tc := range map[string]struct {
		handle gin.HandlerFunc
		query  string
	}{
		"paypal cancel without order":           {h.HandlePayPalCancel, ""},
		"paypal cancel with foreign order":      {h.HandlePayPalCancel, "&token=ORDER-OTHER"},
		"paypal return without order":           {h.HandlePayPalReturn, ""},
		"paypal return with foreign order":      {h.HandlePayPalReturn, "&token=ORDER-OTHER"},
		"paypal return with other provider id":  {h.HandlePayPalReturn, "&token=mp_tracker_0"},
		"mercadopago return without payment":    {h.HandleMercadoPagoReturn, ""},
		"mercadopago return with made-up ids":   {h.HandleMercadoPagoReturn, "&payment_id=1&tracker_id=mp_tracker_x"},
		"mercadopago return with foreign ident": {h.HandleMercadoPagoReturn, "&tracker_id=mp_tracker_other"},
	} {
		t.Run(name, func(t *testing.T) {
			location := redirect(tc.handle, tableBill.ID, tc.query)
			require.Equal(t, "/t/PROOF-1/bill", location.Path)
			require.NotContains(t, location.Query(), "bill_token")

			location = redirect(tc.handle, deliveryBill.ID, tc.query)
			require.Equal(t, "/", location.Path)
			require.NotContains(t, location.Query(), "bill_token")
			require.NotContains(t, location.String(), "DEL-SECRET")
		})
	}

	for name, tc := range map[string]struct {
		handle gin.HandlerFunc
		query  string
	}{
		"paypal order kept after re-keying": {h.HandlePayPalReturn, "&token=ORDER-%d"},
		"paypal cancel of a finished order": {h.HandlePayPalCancel, "&token=ORDER-%d"},
		"mercadopago tracker":               {h.HandleMercadoPagoReturn, "&payment_id=9&tracker_id=mp_tracker_%d"},
		"mercadopago payment":               {h.HandleMercadoPagoReturn, "&payment_id=55500%d"},
	} {
		t.Run(name, func(t *testing.T) {
			location := redirect(tc.handle, tableBill.ID, fmt.Sprintf(tc.query, 0))
			require.Equal(t, "/t/PROOF-1/bill", location.Path)
			require.Equal(t, tableBill.PublicToken, location.Query().Get("bill_token"))

			location = redirect(tc.handle, deliveryBill.ID, fmt.Sprintf(tc.query, 1))
			require.Equal(t, "/delivery/DEL-SECRET/pay", location.Path)
			require.Equal(t, deliveryBill.PublicToken, location.Query().Get("bill_token"))
		})
	}
}

// A delivery bill has no table; the guest must land back on the delivery, not
// on the instance root.
func TestHandlePayPalReturn_DeliveryBillGoesToDeliveryPayPage(t *testing.T) {
	setupHandlerTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Table{}, &database.Bill{}, &database.DeliveryOrder{}, &database.AlternativePayment{}))
	business := createTestBusiness(t)
	bill := createTestBillForBiz(t, business.ID)
	require.NoError(t, database.GetDB().Model(bill).Update("table_id", 0).Error)
	require.NoError(t, database.GetDB().Create(&database.DeliveryOrder{
		BusinessID: business.ID, BillID: bill.ID, DeliveryNumber: "DEL/42", DeliveryType: "delivery",
		CustomerName: "Ana", CustomerPhone: "+100", CustomerLocale: "es-AR",
	}).Error)
	seedPluginTracker(t, bill.ID, "paypal", "ORDER-D", "paypal", database.AltPaymentStatusConfirmed)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/paypal/return?bill_id=%d&token=ORDER-D", bill.ID), nil)
	NewPluginHandlers(nil, nil).HandlePayPalReturn(c)

	require.Equal(t, http.StatusFound, w.Code)
	location, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, "/delivery/DEL%2F42/pay", location.EscapedPath())
	require.Equal(t, "success", location.Query().Get("payment"))
	require.Equal(t, "es-AR", location.Query().Get("lang"), "the guest comes back in the language of the order")

	require.Equal(t, "/delivery/DEL%2F42/pay", callPayPalCancel(t, bill.ID, "ORDER-D").EscapedPath())
}

func setupHeldPayPalShare(t *testing.T) (returnFixture, *database.BillSplitShare) {
	t.Helper()
	fx := setupReturnFixture(t, "paypal", database.BillStatusOpen, "ORDER-SHARE", "capture-share", "USD")
	require.NoError(t, database.GetDB().AutoMigrate(&database.BillSplitShare{}))
	expires := time.Now().UTC().Add(10 * time.Minute)
	share := &database.BillSplitShare{
		BillID: fx.bill.ID, GuestSessionID: "guest-1", DisplayName: "Ana", Mode: "custom",
		Status: database.BillSplitShareStatusHeld, AmountCents: 2500, HoldExpiresAt: &expires,
	}
	require.NoError(t, database.GetDB().Create(share).Error)
	require.NoError(t, database.GetDB().Model(&database.AlternativePayment{}).
		Where("participant_addr = ?", "ORDER-SHARE").
		Update("participant_name", pluginTrackerParticipantName("paypal", &share.ID)).Error)
	return fx, share
}

func trackerStatus(t *testing.T, addr string) database.AlternativePaymentStatus {
	t.Helper()
	var tracker database.AlternativePayment
	require.NoError(t, database.GetDB().Where("participant_addr = ?", addr).First(&tracker).Error)
	return tracker.Status
}

func shareStatus(t *testing.T, id uint) database.BillSplitShareStatus {
	t.Helper()
	var share database.BillSplitShare
	require.NoError(t, database.GetDB().First(&share, id).Error)
	return share.Status
}

func TestHandlePayPalCancel_ReleasesShareSoItCanBePaidAnotherWay(t *testing.T) {
	fx, share := setupHeldPayPalShare(t)
	fx.plugin.status = "CREATED"

	location := callPayPalCancel(t, fx.bill.ID, "ORDER-SHARE")

	require.Equal(t, "cancelled", location.Query().Get("payment"))
	require.Equal(t, database.AltPaymentStatusCancelled, trackerStatus(t, "ORDER-SHARE"))
	require.Equal(t, database.BillSplitShareStatusReleased, shareStatus(t, share.ID))
}

// The cancel URL is public: it may not drop an order that holds the guest's
// money, or one PayPal could not tell us about.
func TestHandlePayPalCancel_KeepsOrderThatMayHoldMoney(t *testing.T) {
	for _, status := range []string{"APPROVED", "COMPLETED"} {
		t.Run(status, func(t *testing.T) {
			fx, share := setupHeldPayPalShare(t)
			fx.plugin.status = status

			location := callPayPalCancel(t, fx.bill.ID, "ORDER-SHARE")

			require.Equal(t, "success", location.Query().Get("payment"))
			require.Equal(t, "ORDER-SHARE", location.Query().Get("payment_id"))
			require.Equal(t, database.AltPaymentStatusPending, trackerStatus(t, "ORDER-SHARE"))
			require.Equal(t, database.BillSplitShareStatusHeld, shareStatus(t, share.ID))
		})
	}
	t.Run("provider unreachable", func(t *testing.T) {
		fx, _ := setupHeldPayPalShare(t)
		fx.plugin.statusErr = fmt.Errorf("timeout")
		callPayPalCancel(t, fx.bill.ID, "ORDER-SHARE")
		require.Equal(t, database.AltPaymentStatusPending, trackerStatus(t, "ORDER-SHARE"))
	})
	t.Run("order of another bill", func(t *testing.T) {
		fx, _ := setupHeldPayPalShare(t)
		callPayPalCancel(t, fx.bill.ID+1, "ORDER-SHARE")
		require.Zero(t, fx.plugin.statusCalls, "no provider call for an order we did not start")
		require.Equal(t, database.AltPaymentStatusPending, trackerStatus(t, "ORDER-SHARE"))
	})
}

func BenchmarkPayPalReturnRedirectSQLite(b *testing.B) {
	gormDB, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(b, err)
	sqlDB, err := gormDB.DB()
	require.NoError(b, err)
	sqlDB.SetMaxOpenConns(1)
	database.SetTestDB(gormDB)
	require.NoError(b, gormDB.AutoMigrate(&database.Business{}, &database.Table{}, &database.Bill{}, &database.Payment{}, &database.AlternativePayment{}))
	require.NoError(b, gormDB.Exec("CREATE TABLE bill_items (id TEXT PRIMARY KEY, bill_id INTEGER, created_at DATETIME)").Error)
	table := &database.Table{BusinessID: 1, TableCode: "BENCH", Name: "Bench"}
	require.NoError(b, gormDB.Create(table).Error)
	bill := &database.Bill{BusinessID: 1, TableID: table.ID, BillNumber: "B-BENCH", Status: database.BillStatusOpen, Items: "[]", TotalAmount: 2500}
	require.NoError(b, gormDB.Create(bill).Error)
	for i := 0; i < 10; i++ {
		seedPluginTracker(b, bill.ID, "paypal", fmt.Sprintf("ORDER-%d", i), "paypal", database.AltPaymentStatusCancelled)
	}
	h := NewPluginHandlers(nil, nil)
	target := fmt.Sprintf("/paypal/cancel?bill_id=%d&token=ORDER-5", bill.ID)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, target, nil)
		h.HandlePayPalCancel(c)
		if location := w.Header().Get("Location"); !strings.Contains(location, "bill_token="+bill.PublicToken) {
			b.Fatal(location)
		}
	}
}
