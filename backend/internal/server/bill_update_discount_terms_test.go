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

// Saving a whole bill keeps the terms its discounts were given on, whatever the
// request says about them.
func TestUpdateBillKeepsStoredDiscountTerms(t *testing.T) {
	const dish, discount = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	gormDB := setupStaffHandlerTestDB(t)
	require.NoError(t, gormDB.AutoMigrate(&database.Table{}, &database.Bill{}, &database.Payment{},
		&database.BillHistoryEvent{}, &database.Menu{}, &database.DeliveryOrder{}))
	createSQLiteBusinessRegressionBillItemsTable(t, gormDB)
	business := createOwnedBusiness(t, "0xOwnerBillTerms", "Bill Terms Biz")
	require.NoError(t, gormDB.Model(business).Updates(map[string]any{"tax_rate": 0, "service_fee_rate": 0}).Error)
	offerID := uint(9)
	terms := database.DiscountTerms{DiscountType: "percentage", DiscountValue: 10, ApplicableTo: "all"}
	bill := &database.Bill{BusinessID: business.ID, BillNumber: "B-TERMS", Status: database.BillStatusOpen, Subtotal: 3600, TotalAmount: 3600}
	require.NoError(t, database.CreateBill(bill, []database.BillItem{
		{ID: dish, Name: "Pasta", Price: 40, Quantity: 1, Subtotal: 40, ItemType: "menu_item"},
		{ID: discount, Name: "Promo", Price: -4, Quantity: 1, Subtotal: -4, ItemType: "discount", SourceOfferID: &offerID, DiscountTerms: &terms},
	}))

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", "0xOwnerBillTerms")
	})
	router.PUT("/bills/:bill_id", UpdateBill)
	w := performBusinessJSONRequest(t, router, http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{
		"items": []map[string]any{
			{"id": dish, "name": "Pasta", "price": 40, "quantity": 2, "subtotal": 80, "item_type": "menu_item"},
			{"id": discount, "name": "Promo", "price": -4, "quantity": 1, "subtotal": -4, "item_type": "discount", "source_offer_id": offerID,
				"discount_terms": map[string]any{"discount_type": "percentage", "discount_value": 100, "applicable_to": "all"}},
		},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var row database.BillItem
	require.NoError(t, gormDB.First(&row, "id = ?", discount).Error)
	require.Equal(t, &terms, row.DiscountTerms)
	var stored database.Bill
	require.NoError(t, gormDB.First(&stored, bill.ID).Error)
	var snapshot []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(stored.Items), &snapshot))
	require.Equal(t, &terms, snapshot[1].DiscountTerms)
}
