package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Adding a line or saving the lines of a delivery bill must keep the delivery
// fee and driver tip, which are only in its total.
func TestEditingDeliveryBillOverHTTPKeepsFeeAndTip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gormDB := setupStaffHandlerTestDB(t)
	require.NoError(t, gormDB.AutoMigrate(&database.Table{}, &database.Bill{}, &database.Payment{},
		&database.BillHistoryEvent{}, &database.Menu{}, &database.DeliveryOrder{}))
	createSQLiteBusinessRegressionBillItemsTable(t, gormDB)
	business := createOwnedBusiness(t, "0xOwnerDeliveryFee", "Delivery Fee Biz")

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", "0xOwnerDeliveryFee")
	})
	router.PUT("/bills/:bill_id", UpdateBill)
	router.POST("/bills/:bill_id/items", AddBillItem)

	const line = "11111111-1111-4111-8111-111111111111"
	raw, err := json.Marshal([]database.BillItem{{ID: line, Name: "Pasta", Price: 40, Quantity: 1, Subtotal: 40, ItemType: "menu_item"}})
	require.NoError(t, err)
	bill := &database.Bill{
		BusinessID: business.ID, BillNumber: "B-FEE", Status: database.BillStatusOpen, Items: string(raw),
		Subtotal: 4000, TotalAmount: 4800,
	}
	require.NoError(t, gormDB.Create(bill).Error)
	require.NoError(t, gormDB.Create(&database.DeliveryOrder{
		BusinessID: business.ID, BillID: bill.ID, DeliveryNumber: "D-1", CustomerName: "Guest", CustomerPhone: "1",
		Status: database.DeliveryStatusConfirmed, DeliveryFee: 500, DriverTip: 300,
	}).Error)
	requireCharges := func(subtotal int64) {
		t.Helper()
		var stored database.Bill
		require.NoError(t, gormDB.First(&stored, bill.ID).Error)
		require.Equal(t, subtotal, stored.Subtotal)
		require.EqualValues(t, 800, stored.TotalAmount-stored.Subtotal-stored.TaxAmount-stored.ServiceFeeAmount)
	}

	w := performBusinessJSONRequest(t, router, http.MethodPost, fmt.Sprintf("/bills/%d/items", bill.ID),
		map[string]any{"name": "Cola", "price": 10, "quantity": 1, "menu_item_id": "cola"})
	require.Less(t, w.Code, 300, w.Body.String())
	requireCharges(5000)

	w = performBusinessJSONRequest(t, router, http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{
		"items": []map[string]any{{"id": line, "menu_item_id": "pasta", "name": "Pasta", "price": 40, "quantity": 2, "subtotal": 80}},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	requireCharges(8000)
}
