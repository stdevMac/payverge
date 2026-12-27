package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/handlers"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// setupBilledOrderDB creates a bill the way staff do from "Create bill": the
// priced lines are charged on it before any kitchen order exists.
func setupBilledOrderDB(t *testing.T) (uint, *database.Bill) {
	t.Helper()
	bizID, _ := setupOperatorOrderIdemDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.BillHistoryEvent{}, &database.DeliveryOrder{},
		&database.InventorySettings{}, &database.InventoryItem{}, &database.InventoryMovement{}, &database.InventoryRecipe{},
		&database.PrintJob{}, &database.Counter{},
	))
	// SQLite cannot run the model's gen_random_uuid() default.
	require.NoError(t, db.Exec(`
		CREATE TABLE bill_items (
			id TEXT PRIMARY KEY,
			bill_id INTEGER NOT NULL,
			menu_item_id TEXT DEFAULT '',
			name TEXT NOT NULL,
			price REAL NOT NULL,
			quantity INTEGER NOT NULL,
			options TEXT,
			item_type TEXT DEFAULT 'menu_item',
			bundle_id INTEGER,
			parent_bundle_id INTEGER,
			source_offer_id INTEGER,
			discount_terms TEXT,
			order_id INTEGER,
			subtotal REAL NOT NULL,
			created_at DATETIME
		)
	`).Error)
	categories, err := json.Marshal([]database.MenuCategory{{
		ID: "cat-1", Name: "Mains",
		Items: []database.MenuItem{{
			ID: "item-1", Name: "Burger", Price: 10, IsAvailable: true,
			Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese", PriceChange: 2}},
		}},
	}})
	require.NoError(t, err)
	require.NoError(t, db.Model(&database.Menu{}).Where("business_id = ?", bizID).
		Update("categories", string(categories)).Error)

	priced, _, err := services.PriceOrderInputsByBusinessID(bizID, []services.PromotionInputLine{
		{Name: "Burger", MenuItemID: "item-1", Quantity: 1, Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese"}}},
		{Name: "Burger", MenuItemID: "item-1", Quantity: 1, Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese"}}},
	})
	require.NoError(t, err)
	bill := &database.Bill{
		BusinessID: bizID, Status: database.BillStatusOpen, Subtotal: 2400, TotalAmount: 2400,
		SettlementAddr: "0xS", TippingAddr: "0xT",
	}
	lines := services.PromotionLinesToBillItems(priced.Lines)
	for i := range lines {
		lines[i].ID = "" // the create-bill handler leaves ids to the database layer
	}
	require.NoError(t, database.CreateBill(bill, lines))
	return bizID, bill
}

func postBilledOrder(bizID, billID uint, actor, requestID string) *httptest.ResponseRecorder {
	h := handlers.NewOrderHandler(nil)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("staff_email", actor); c.Next() })
	r.POST("/api/v1/businesses/:id/orders", h.CreateOrder)
	line := `{"menu_item_id":"item-1","menu_item_name":"Burger","quantity":1,"price":10,"options":[{"id":"cheese","name":"Cheese","price_change":2}],"special_requests":%q}`
	body := fmt.Sprintf(`{"bill_id":%d,"items_on_bill":true,"items":[%s,%s]}`, billID,
		fmt.Sprintf(line, "no onion"), fmt.Sprintf(line, ""))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/businesses/%d/orders", bizID), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", requestID)
	r.ServeHTTP(w, req)
	return w
}

func billAndLines(t *testing.T, billID uint) (database.Bill, []database.BillItem) {
	t.Helper()
	var bill database.Bill
	require.NoError(t, database.GetDB().First(&bill, billID).Error)
	var lines []database.BillItem
	require.NoError(t, database.GetDB().Where("bill_id = ?", billID).Find(&lines).Error)
	return bill, lines
}

func TestCreateOrder_ApprovingItemsAlreadyOnTheBillDoesNotChargeThemAgain(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bizID, bill := setupBilledOrderDB(t)

	w := postBilledOrder(bizID, bill.ID, "staff@example.test", "first")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var order database.Order
	require.NoError(t, database.GetDB().Where("bill_id = ?", bill.ID).First(&order).Error)
	assert.Contains(t, order.Items, "no onion")
	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "staff", ""))

	saved, lines := billAndLines(t, bill.ID)
	assert.Equal(t, int64(2400), saved.TotalAmount)
	require.Len(t, lines, 2)
	for _, line := range lines {
		require.NotNil(t, line.OrderID)
		assert.Equal(t, order.ID, *line.OrderID)
		assert.Contains(t, order.Items, line.ID, "voids match the ticket line by the bill line's id")
	}

	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, "staff", "guest left"))
	saved, lines = billAndLines(t, bill.ID)
	assert.Zero(t, saved.TotalAmount)
	assert.Empty(t, lines)
}

func TestCreateOrder_ItemsOnBillCannotReachTheKitchenTwice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bizID, bill := setupBilledOrderDB(t)

	require.Equal(t, http.StatusCreated, postBilledOrder(bizID, bill.ID, "staff@example.test", "first").Code)

	replay := postBilledOrder(bizID, bill.ID, "staff@example.test", "first")
	require.Equal(t, http.StatusOK, replay.Code, replay.Body.String())
	assert.Contains(t, replay.Body.String(), `"duplicate":true`)

	// A colleague, or the same person after a reload, has no shared request id.
	other := postBilledOrder(bizID, bill.ID, "other@example.test", "second")
	require.Equal(t, http.StatusConflict, other.Code, other.Body.String())
	assert.Contains(t, other.Body.String(), "order_items_not_on_bill")

	var count int64
	require.NoError(t, database.GetDB().Model(&database.Order{}).Where("bill_id = ?", bill.ID).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

// Up to 1.3.1 an order did not own the bill's lines. While one still waits, the
// bill offers its dishes to the kitchen again, which must not cook them twice.
func TestCreateOrder_ItemsOfAnOldWaitingOrderCannotReachTheKitchenTwice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	bizID, bill := setupBilledOrderDB(t)
	db := database.GetDB()
	cheese := []database.MenuItemOption{{ID: "cheese", Name: "Cheese", PriceChange: 2}}
	items, err := json.Marshal([]database.OrderItem{
		{ID: "item-item-1-171", MenuItemID: "item-1", MenuItemName: "Burger", ItemType: "menu_item", Quantity: 1, Price: 10, Options: cheese, Subtotal: 12},
		{ID: "item-item-1-172", MenuItemID: "item-1", MenuItemName: "Burger", ItemType: "menu_item", Quantity: 1, Price: 10, Options: cheese, Subtotal: 12},
	})
	require.NoError(t, err)
	old := database.Order{BillID: bill.ID, BusinessID: bizID, OrderNumber: "O-old", Status: database.OrderStatusPending,
		CreatedBy: "staff@example.test", Items: string(items)}
	require.NoError(t, db.Create(&old).Error)

	again := postBilledOrder(bizID, bill.ID, "staff@example.test", "again")
	require.Equal(t, http.StatusConflict, again.Code, again.Body.String())
	assert.Contains(t, again.Body.String(), "order_items_not_on_bill")
	var count int64
	require.NoError(t, db.Model(&database.Order{}).Where("bill_id = ?", bill.ID).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// After a reload the bill no longer offers them.
	saved, lines := billAndLines(t, bill.ID)
	var snapshot []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(saved.Items), &snapshot))
	for _, line := range append(lines, snapshot...) {
		require.NotNil(t, line.OrderID)
		assert.Equal(t, old.ID, *line.OrderID)
	}

	require.NoError(t, database.UpdateOrderStatus(old.ID, database.OrderStatusApproved, "staff", ""))
	saved, _ = billAndLines(t, bill.ID)
	assert.Equal(t, int64(2400), saved.TotalAmount, "charged once")
}

// A server that starts after the upgrade links such an order at once, so the
// bill does not offer its dishes to the kitchen at all.
func TestStartLinksOrdersFromBeforeLinks(t *testing.T) {
	bizID, bill := setupBilledOrderDB(t)
	db := database.GetDB()
	line := func(name string, extra bool) string {
		items, err := json.Marshal([]database.OrderItem{
			{ID: "item-1", MenuItemID: "item-1", MenuItemName: name, ItemType: "menu_item", Quantity: 1, Price: 10, NotOnBill: extra,
				Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese", PriceChange: 2}}, Subtotal: 12},
			{ID: "item-2", MenuItemID: "item-1", MenuItemName: name, ItemType: "menu_item", Quantity: 1, Price: 10, NotOnBill: extra,
				Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese", PriceChange: 2}}, Subtotal: 12},
		})
		require.NoError(t, err)
		return string(items)
	}
	extra := database.Order{BillID: bill.ID, BusinessID: bizID, OrderNumber: "O-extra", Status: database.OrderStatusPending,
		CreatedBy: "staff@example.test", Items: line("Burger", true)}
	require.NoError(t, db.Create(&extra).Error)
	seen, err := database.LinkOrdersFromBeforeLinks()
	require.NoError(t, err)
	assert.Zero(t, seen, "an order that says its dishes are extra")

	old := database.Order{BillID: bill.ID, BusinessID: bizID, OrderNumber: "O-old", Status: database.OrderStatusPending,
		CreatedBy: "staff@example.test", Items: line("Burger", false)}
	require.NoError(t, db.Create(&old).Error)
	seen, err = database.LinkOrdersFromBeforeLinks()
	require.NoError(t, err)
	assert.Equal(t, 1, seen)
	saved, lines := billAndLines(t, bill.ID)
	require.Len(t, lines, 2)
	for _, line := range lines {
		require.NotNil(t, line.OrderID)
		assert.Equal(t, old.ID, *line.OrderID)
	}
	assert.Equal(t, int64(2400), saved.TotalAmount)

	seen, err = database.LinkOrdersFromBeforeLinks()
	require.NoError(t, err)
	assert.Zero(t, seen, "the next start has nothing to do")
}
