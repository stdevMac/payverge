package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

const (
	changedLineA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	changedLineB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// changedOrderBill is an open table bill whose lines, 3x Milanesa and
// 1x Ensalada at 10.00, are one kitchen order.
func changedOrderBill(t *testing.T, status database.OrderStatus) (*database.Business, *database.Bill, *database.Order) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := setupCancelTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.Menu{}, &database.StaffNotification{}, &database.Payment{}, &database.AlternativePayment{},
		&database.BillSplitShare{}))
	business := createOwnedBusiness(t, "0xOwnerChange", "Change "+t.Name())
	table := &database.Table{BusinessID: business.ID, Name: "T1", TableCode: "tc-" + t.Name(), IsActive: true}
	require.NoError(t, db.Create(table).Error)
	bill := createCancelTestBill(t, business.ID, table.ID)
	order := createCancelTestOrder(t, business.ID, bill.ID, status)
	items := []database.OrderItem{
		{ID: changedLineA, MenuItemID: "a", MenuItemName: "Milanesa", Price: 10, Quantity: 3, Subtotal: 30, CreatedAt: time.Now()},
		{ID: changedLineB, MenuItemID: "b", MenuItemName: "Ensalada", Price: 10, Quantity: 1, Subtotal: 10, CreatedAt: time.Now()},
	}
	lines := make([]database.BillItem, 0, len(items))
	for _, item := range items {
		lines = append(lines, database.BillItem{ID: item.ID, BillID: bill.ID, MenuItemID: item.MenuItemID, Name: item.MenuItemName,
			Price: item.Price, Quantity: item.Quantity, Subtotal: item.Subtotal, ItemType: "menu_item", OrderID: &order.ID, CreatedAt: time.Now()})
	}
	orderJSON, err := json.Marshal(items)
	require.NoError(t, err)
	billJSON, err := json.Marshal(lines)
	require.NoError(t, err)
	require.NoError(t, db.Model(order).Update("items", string(orderJSON)).Error)
	require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"items": string(billJSON), "subtotal": 4000, "total_amount": 4000}).Error)
	require.NoError(t, db.Create(&lines).Error)
	return business, bill, order
}

// eventsOf runs change and returns the venue's live events by type.
func eventsOf(t *testing.T, businessID uint, change func()) map[string][]json.RawMessage {
	t.Helper()
	ch, _, unsubscribe := events.GetHub().SubscribeWithReplayTopic(businessID, 0)
	defer unsubscribe()
	change()
	got := map[string][]json.RawMessage{}
	for {
		select {
		case event := <-ch:
			got[event.Type] = append(got[event.Type], event.Data)
		case <-time.After(100 * time.Millisecond):
			return got
		}
	}
}

func adjustLine(t *testing.T, billID uint, line string, body map[string]interface{}) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("address", "0xOwnerChange")
	c.Params = gin.Params{{Key: "bill_id", Value: fmt.Sprint(billID)}, {Key: "item_id", Value: line}}
	c.Request = httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	AdjustBillItem(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestBillEditTellsTheKitchenScreens(t *testing.T) {
	void := map[string]interface{}{"void": true, "reason": "wrong dish"}
	for name, tc := range map[string]struct {
		status database.OrderStatus
		body   map[string]interface{}
		want   map[string]int
	}{
		"dish taken off":            {database.OrderStatusApproved, void, map[string]int{"Ensalada": 1}},
		"fewer while cooking":       {database.OrderStatusInKitchen, map[string]interface{}{"quantity": 1}, map[string]int{"Milanesa": 1, "Ensalada": 1}},
		"more on a waiting order":   {database.OrderStatusPending, map[string]interface{}{"quantity": 5}, map[string]int{"Milanesa": 5, "Ensalada": 1}},
		"dish taken off a new one":  {database.OrderStatusPending, void, map[string]int{"Ensalada": 1}},
		"served food is not edited": {database.OrderStatusOrderDelivered, void, nil},
	} {
		t.Run(name, func(t *testing.T) {
			business, bill, order := changedOrderBill(t, tc.status)
			got := eventsOf(t, business.ID, func() { adjustLine(t, bill.ID, changedLineA, tc.body) })
			require.Len(t, got["bill.updated"], 1)
			require.Empty(t, got["order.cancelled"])
			if tc.want == nil {
				require.Empty(t, got["order.updated"])
				return
			}
			require.Len(t, got["order.updated"], 1)
			var sent struct {
				ID    uint                 `json:"id"`
				Items []database.OrderItem `json:"items"`
			}
			require.NoError(t, json.Unmarshal(got["order.updated"][0], &sent))
			require.Equal(t, order.ID, sent.ID)
			quantities := map[string]int{}
			for _, item := range sent.Items {
				quantities[item.MenuItemName] = item.Quantity
			}
			require.Equal(t, tc.want, quantities)
		})
	}
}

// However staff cancel an order whose food is ready, nothing keeps asking for it.
func TestCancelledOrderLeavesNoAlertAndNoReadyNotice(t *testing.T) {
	for name, cancel := range map[string]func(t *testing.T, bill *database.Bill, order *database.Order){
		"cancel route": func(t *testing.T, _ *database.Bill, order *database.Order) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Set("address", "0xOwnerChange")
			c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(order.BusinessID)}, {Key: "orderId", Value: fmt.Sprint(order.ID)}}
			c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{"reason":"guest left"}`)))
			c.Request.Header.Set("Content-Type", "application/json")
			CancelOrder(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		},
		"every dish voided": func(t *testing.T, bill *database.Bill, _ *database.Order) {
			for _, line := range []string{changedLineA, changedLineB} {
				adjustLine(t, bill.ID, line, map[string]interface{}{"void": true, "reason": "guest left"})
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			business, bill, order := changedOrderBill(t, database.OrderStatusOrderReady)
			db := database.GetDB()
			alert := &database.OperationalAlert{BusinessID: business.ID, AlertType: database.OperationalAlertTypeOrderNew,
				ResourceType: database.OperationalAlertResourceTypeOrder, ResourceID: int64(order.ID),
				Priority: database.OperationalAlertPriorityHigh, Status: database.OperationalAlertStatusOpen, Title: "New order", LastEventAt: time.Now()}
			require.NoError(t, db.Create(alert).Error)
			require.NoError(t, db.Create(&database.StaffNotification{BusinessID: business.ID, StaffID: 7, Kind: OrderReadyNoticeKind, Title: "Food is ready",
				URL: fmt.Sprintf("/business/%d/dashboard?tab=tables&order=%d&tableId=%d", business.ID, order.ID, bill.TableID)}).Error)

			got := eventsOf(t, business.ID, func() { cancel(t, bill, order) })
			require.Len(t, got["order.cancelled"], 1)
			require.Len(t, got["notification.new"], 1)
			var left int64
			require.NoError(t, db.Model(&database.StaffNotification{}).Count(&left).Error)
			require.Zero(t, left)
			require.NoError(t, db.First(alert, alert.ID).Error)
			require.Equal(t, database.OperationalAlertStatusResolved, alert.Status)
		})
	}
}
