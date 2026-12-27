package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	requestmiddleware "github.com/stdevmac/payverge/backend/internal/middleware"
)

type billWithOrder struct {
	Bill  database.Bill       `json:"bill"`
	Items []database.BillItem `json:"items"`
	Order *database.Order     `json:"order"`
}

func setupBillKitchenOrder(t *testing.T) (*database.Business, func(body, key string) *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	business, counter, _ := setupBusinessBillOrderabilityTest(t, database.InventoryAvailabilityModeManual)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Order{}, &database.Payment{}, &database.AlternativePayment{}, &requestmiddleware.IdempotencyKey{}))
	previous := rbacMiddleware
	rbacMiddleware = &RBACMiddleware{db: nil}
	t.Cleanup(func() { rbacMiddleware = previous })
	r := gin.New()
	r.POST("/businesses/:id/bills", func(c *gin.Context) {
		c.Set("address", business.OwnerAddress)
		c.Set("business_owner_address", business.OwnerAddress)
		c.Set("token_type", "web3")
	},
		requestmiddleware.Idempotency(db, "POST /businesses/:id/bills"), CreateBill)
	return business, func(body, key string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body = strings.Replace(body, "COUNTER", fmt.Sprint(counter.ID), 1)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/businesses/%d/bills", business.ID), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set(requestmiddleware.IdempotencyHeaderName, key)
		}
		r.ServeHTTP(w, req)
		return w
	}
}

const billToKitchen = `{"counter_id":COUNTER,"send_to_kitchen":true,"notes":"birthday","items":[
	{"name":"Burger","menu_item_id":"burger","quantity":2,"price":0.01,"special_requests":"no onion",
	 "discount_terms":{"type":"percentage","value":90}},
	{"name":"Burger","menu_item_id":"burger","quantity":1,"price":10}]}`

func TestCreateBillSendsItsOrderToTheKitchen(t *testing.T) {
	business, create := setupBillKitchenOrder(t)
	db := database.GetDB()
	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created")
	defer cancel()

	w := create(billToKitchen, "one-press")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var got billWithOrder
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.NotNil(t, got.Order)
	require.Equal(t, database.OrderStatusPending, got.Order.Status)
	require.Equal(t, "birthday", got.Order.Notes)

	bill, lines, err := database.GetBillByID(got.Bill.ID)
	require.NoError(t, err)
	require.EqualValues(t, 3000, bill.Subtotal, "the menu's price, not the sent one")
	require.Len(t, lines, 2)
	for _, line := range lines {
		require.NotNil(t, line.OrderID, line.Name)
		require.Equal(t, got.Order.ID, *line.OrderID)
		require.Nil(t, line.DiscountTerms, "a client cannot send the terms of a discount")
	}
	_, dishes, err := database.GetOrderByID(got.Order.ID)
	require.NoError(t, err)
	require.Len(t, dishes, 2)
	require.Equal(t, "no onion", dishes[0].SpecialRequests)
	require.Equal(t, 2, dishes[0].Quantity)

	require.Len(t, stream, 1)
	require.Contains(t, string((<-stream).Data), `"counter_name":"Front"`)
	require.Len(t, alertStatuses(t, business.ID, database.OperationalAlertTypeOrderNew), 1)

	var alerts []database.OperationalAlert
	require.NoError(t, db.Where("business_id = ?", business.ID).Find(&alerts).Error)
	require.Len(t, alerts, 2, "the bill and the order")
	for _, alert := range alerts {
		require.Contains(t, string(alert.Metadata), `"client_key":"one-press"`)
	}

	again := create(billToKitchen, "one-press")
	require.Equal(t, http.StatusCreated, again.Code)
	require.JSONEq(t, w.Body.String(), again.Body.String(), "a retry gets the first bill and order")
	require.Empty(t, stream)
	var orders int64
	require.NoError(t, db.Model(&database.Order{}).Count(&orders).Error)
	require.EqualValues(t, 1, orders)
}

func TestCreateBillLeavesNoBillWhenItsOrderFails(t *testing.T) {
	_, create := setupBillKitchenOrder(t)
	db := database.GetDB()
	const name = "test:fail_order_insert"
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "orders" {
			_ = tx.AddError(errors.New("injected"))
		}
	}))
	w := create(billToKitchen, "one-press")
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	var bills int64
	require.NoError(t, db.Model(&database.Bill{}).Count(&bills).Error)
	require.Zero(t, bills, "no bill charges dishes the kitchen never got")

	require.NoError(t, db.Callback().Create().Remove(name))
	require.Equal(t, http.StatusCreated, create(billToKitchen, "one-press").Code, "the same press works again")
	require.NoError(t, db.Model(&database.Bill{}).Count(&bills).Error)
	require.EqualValues(t, 1, bills)
}

// A page from before the update creates the bill alone and sends its order in a
// second request.
func TestCreateBillAloneStaysWithoutAnOrder(t *testing.T) {
	_, create := setupBillKitchenOrder(t)
	w := create(strings.Replace(billToKitchen, `"send_to_kitchen":true,`, "", 1), "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var got billWithOrder
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Nil(t, got.Order)
	for _, line := range got.Items {
		require.Nil(t, line.OrderID)
	}
}

// Creating bills is a permission of its own.
func TestCreateBillToKitchenNeedsThePermissionToOrder(t *testing.T) {
	setupBillKitchenOrder(t)
	for role, want := range map[database.StaffRole]bool{
		database.StaffRoleManager: true, database.StaffRoleServer: true, database.StaffRoleKitchen: false,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("token_type", "staff")
		c.Set("staff_role", string(role))
		require.Equal(t, want, mayCreateOrders(c), role)
	}
}
