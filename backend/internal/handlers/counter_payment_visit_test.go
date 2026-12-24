package handlers

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

type counterVisitFixture struct {
	router     *gin.Engine
	bill       *database.Bill
	customerID uint
	path       string
}

// newCounterVisitFixture opens a $20 bill of a loyalty member at a venue with
// the CRM on and a program of 1 point per dollar.
func newCounterVisitFixture(t testing.TB, suffix string) counterVisitFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := setupPaymentRegressionDB(t)
	require.NoError(t, db.AutoMigrate(&database.LoyaltyProgram{}, &database.LoyaltyTier{}))

	ownerID := uint(7)
	business := createPaymentRegressionBusiness(t, suffix, &ownerID, "owner@example.com")
	require.NoError(t, db.Model(business).Update("crm_enabled", true).Error)
	require.NoError(t, db.Create(&database.LoyaltyProgram{BusinessID: business.ID, Enabled: true, PointsPerDollar: 1}).Error)
	openPaymentRegressionCashSession(t, business.ID)
	customer := createPaymentRegressionCustomer(t, suffix+"@example.com")
	connectPaymentRegressionCustomer(t, customer.ID, business.ID)
	bill := createPaymentRegressionBill(t, business.ID, 20)
	require.NoError(t, db.Model(bill).Update("crm_customer_id", customer.ID).Error)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "user")
		c.Set("user_id", ownerID)
		c.Set("email", "owner@example.com")
		c.Next()
	})
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	router.POST("/inside/bills/:bill_id/alternative-payment", handler.MarkAlternativePayment)
	return counterVisitFixture{
		router: router, bill: bill, customerID: customer.ID,
		path: fmt.Sprintf("/inside/bills/%d/alternative-payment", bill.ID),
	}
}

func (f counterVisitFixture) pay(t testing.TB, body map[string]any) int {
	t.Helper()
	body["business_confirmation"] = true
	return performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path, body).Code
}

func (f counterVisitFixture) requireOneVisit(t *testing.T) {
	t.Helper()
	assertSinglePaymentCRMVisitForCustomer(t, f.bill.ID, f.customerID)
	var connection database.CustomerBusiness
	require.NoError(t, database.GetDB().Where("customer_id = ?", f.customerID).First(&connection).Error)
	require.Equal(t, 20, connection.LoyaltyPoints)
	require.Equal(t, 1, connection.VisitCount)
}

func TestMarkAlternativePayment_RecordsVisitWhenBillIsPaid(t *testing.T) {
	for _, method := range []string{"cash", "card"} {
		t.Run(method, func(t *testing.T) {
			f := newCounterVisitFixture(t, "visit-direct-"+method)

			require.Equal(t, http.StatusOK, f.pay(t, map[string]any{"amount": "5.00", "payment_method": method}))
			assertNoPaymentCRMVisitForCustomer(t, f.bill.ID, f.customerID)

			final := map[string]any{"amount": "15.00", "payment_method": method}
			require.Equal(t, http.StatusOK, f.pay(t, final))
			f.requireOneVisit(t)

			require.Equal(t, http.StatusOK, f.pay(t, final), "a repeated request is answered, not applied")
			f.requireOneVisit(t)
		})
	}
}

func TestMarkAlternativePayment_RecordsVisitWhenRequestIsConfirmed(t *testing.T) {
	f := newCounterVisitFixture(t, "visit-request")
	pending := &database.AlternativePayment{
		BillID: f.bill.ID, ParticipantAddr: "guest", ParticipantName: "Jane", Amount: 2000,
		PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusPending,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	require.NoError(t, database.GetDB().Create(pending).Error)
	body := map[string]any{"request_id": pending.ID, "amount": "20.00", "payment_method": "cash"}

	require.Equal(t, http.StatusOK, f.pay(t, body))
	f.requireOneVisit(t)

	require.Equal(t, http.StatusConflict, f.pay(t, body))
	f.requireOneVisit(t)
}

func TestMarkAlternativePayment_RecordsVisitWhenLastSplitShareIsPaid(t *testing.T) {
	f := newCounterVisitFixture(t, "visit-split")
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	f.router.POST("/guest/bill/:bill_token/request-alternative-payment", handler.RequestAlternativePayment)

	share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
		BillID: f.bill.ID, GuestSessionID: "guest-visit", Mode: database.BillSplitModeCustom,
		AmountCents: 1000, IdempotencyKey: "guest-visit", HoldTTL: 5 * time.Minute, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	w := performPaymentRegressionRequestWithGuestSession(t, f.router, http.MethodPost,
		fmt.Sprintf("/guest/bill/%s/request-alternative-payment", f.bill.PublicToken), map[string]any{
			"amount": "10.00", "payment_method": "cash", "split_share_id": share.ID,
		}, "guest-visit")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var pending database.AlternativePayment
	require.NoError(t, database.GetDB().
		Where("bill_id = ? AND status = ?", f.bill.ID, database.AltPaymentStatusPending).First(&pending).Error)

	require.Equal(t, http.StatusOK, f.pay(t, map[string]any{"amount": "10.00", "payment_method": "card"}))
	assertNoPaymentCRMVisitForCustomer(t, f.bill.ID, f.customerID)
	require.Equal(t, http.StatusOK, f.pay(t, map[string]any{
		"request_id": pending.ID, "amount": "10.00", "payment_method": "cash",
	}))
	f.requireOneVisit(t)
}

func TestMarkAlternativePayment_VisitFailureDoesNotFailPayment(t *testing.T) {
	f := newCounterVisitFixture(t, "visit-failure")
	require.NoError(t, database.GetDB().Migrator().DropTable(&database.CustomerVisit{}))

	require.Equal(t, http.StatusOK, f.pay(t, map[string]any{"amount": "20.00", "payment_method": "cash"}))

	var bill database.Bill
	require.NoError(t, database.GetDB().First(&bill, f.bill.ID).Error)
	require.Equal(t, database.BillStatusPaid, bill.Status)
	require.EqualValues(t, 2000, bill.PaidAmount)
}

// Cancelling an order from the kitchen board can lower the total to what the
// guest already paid.
func TestUpdateOrderStatus_CancelThatSettlesBillRecordsVisit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, business := setupOrderChangeTicketDB(t)
	require.NoError(t, db.AutoMigrate(&database.Staff{}, &database.StaffPermissionDeny{}, &database.BusinessAlertSettings{}))
	server.InitializeRBAC(database.GetDBWrapper())
	bill, order := seedApprovedOrder(t, db, business, "visit", false)
	require.NoError(t, db.Create(&database.BillItem{
		ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", BillID: bill.ID, MenuItemID: "menu-c",
		Name: "Flan", Price: 5, Quantity: 1, Subtotal: 5, ItemType: "menu_item",
	}).Error)
	require.NoError(t, db.Model(bill).Updates(map[string]any{
		"subtotal": 3300, "total_amount": 3300, "paid_amount": 500,
		"status": database.BillStatusPartial, "crm_customer_id": 9,
	}).Error)

	var recorded []uint
	server.SetPaidBillVisitRecorder(func(billID uint) error {
		recorded = append(recorded, billID)
		return nil
	})
	t.Cleanup(func() { server.SetPaidBillVisitRecorder(nil) })

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("address", "0xowner")
		c.Next()
	})
	router.PUT("/businesses/:id/orders/:orderId/status", UpdateOrderStatus)
	path := fmt.Sprintf("/businesses/%d/orders/%d/status", business.ID, order.ID)
	w := performPaymentRegressionRequest(t, router, http.MethodPut, path, map[string]any{
		"status": database.OrderStatusOrderCancelled, "reason": "guest left",
	})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []uint{bill.ID}, recorded)
}

// BenchmarkMarkAlternativePayment measures a counter payment that pays the bill
// in full, for a walk-in and for a loyalty member.
func BenchmarkMarkAlternativePayment(b *testing.B) {
	for _, member := range []bool{false, true} {
		b.Run(map[bool]string{false: "walk_in", true: "member"}[member], func(b *testing.B) {
			f := newCounterVisitFixture(b, "bench")
			db := database.GetDB()
			db.Logger = db.Logger.LogMode(logger.Silent)
			paths := make([]string, b.N)
			for i := range paths {
				bill := createPaymentRegressionBill(b, f.bill.BusinessID, 20)
				if member {
					require.NoError(b, db.Model(bill).Update("crm_customer_id", f.customerID).Error)
				}
				paths[i] = fmt.Sprintf("/inside/bills/%d/alternative-payment", bill.ID)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for _, path := range paths {
				f.path = path
				if code := f.pay(b, map[string]any{"amount": "20.00", "payment_method": "cash"}); code != http.StatusOK {
					b.Fatalf("status %d", code)
				}
			}
		})
	}
}
