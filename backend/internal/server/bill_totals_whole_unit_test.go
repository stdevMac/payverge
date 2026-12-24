package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Operator edits load the venue through a narrow projection. It must carry the
// billing currency, or the bill silently falls back to cent rounding.
func TestUpdateBill_WholeUnitCurrencyRoundsTaxAndService(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gormDB := setupStaffHandlerTestDB(t)
	require.NoError(t, gormDB.AutoMigrate(&database.Table{}, &database.Bill{}, &database.Payment{}, &database.BillHistoryEvent{}, &database.Menu{}))
	createSQLiteBusinessRegressionBillItemsTable(t, gormDB)
	business := createOwnedBusiness(t, "0xOwnerWholeUnit", "Whole Unit Biz")
	business.TaxRate, business.ServiceFeeRate, business.DefaultCurrency = 19, 10, "CLP"
	require.NoError(t, gormDB.Save(business).Error)
	bill := &database.Bill{BusinessID: business.ID, BillNumber: "WU-1", Status: database.BillStatusOpen, Items: "[]"}
	require.NoError(t, gormDB.Create(bill).Error)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", "0xOwnerWholeUnit")
	})
	router.PUT("/bills/:bill_id", UpdateBill)
	w := performBusinessJSONRequest(t, router, http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{
		"items": []map[string]any{{"id": "a", "menu_item_id": "a", "name": "Lomo", "price": 9995, "quantity": 1}},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var stored database.Bill
	require.NoError(t, gormDB.First(&stored, bill.ID).Error)
	require.EqualValues(t, 189900, stored.TaxAmount)        // 1899.05
	require.EqualValues(t, 100000, stored.ServiceFeeAmount) // 999.5
	require.EqualValues(t, 999500+189900+100000, stored.TotalAmount)
}
