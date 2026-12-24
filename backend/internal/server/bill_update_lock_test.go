package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The bill can change between the read that opens a bill edit and its locked
// write. The new total must be computed from the locked row.
func TestUpdateBillComputesTotalUnderTheRowLock(t *testing.T) {
	const line = "11111111-1111-4111-8111-111111111111"
	tests := []struct {
		name       string
		concurrent map[string]any
		wantCode   int
		wantTotal  int64
	}{
		{"points redeemed meanwhile stay taken off", map[string]any{"loyalty_discount_cents": 1000, "total_amount": 3000}, http.StatusOK, 7000},
		{"a part payment meanwhile refuses the edit", map[string]any{"paid_amount": 3000, "status": database.BillStatusPartial}, http.StatusConflict, 4000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			gormDB := setupStaffHandlerTestDB(t)
			require.NoError(t, gormDB.AutoMigrate(&database.Table{}, &database.Bill{}, &database.Payment{},
				&database.BillHistoryEvent{}, &database.Menu{}, &database.DeliveryOrder{}))
			createSQLiteBusinessRegressionBillItemsTable(t, gormDB)
			business := createOwnedBusiness(t, "0xOwnerBillLock", "Bill Lock Biz")
			require.NoError(t, gormDB.Model(business).Updates(map[string]any{"tax_rate": 0, "service_fee_rate": 0}).Error)

			raw, err := json.Marshal([]database.BillItem{{ID: line, Name: "Pasta", Price: 40, Quantity: 1, Subtotal: 40, ItemType: "menu_item"}})
			require.NoError(t, err)
			bill := &database.Bill{
				BusinessID: business.ID, BillNumber: "B-LOCK", Status: database.BillStatusOpen, Items: string(raw),
				Subtotal: 4000, TotalAmount: 4000,
			}
			require.NoError(t, gormDB.Create(bill).Error)

			// The other writer commits right after the handler read the bill.
			done := false
			require.NoError(t, gormDB.Callback().Query().After("gorm:after_query").Register("test:concurrent_bill_write", func(tx *gorm.DB) {
				if done || tx.Statement.Table != "bills" {
					return
				}
				done = true
				require.NoError(t, gormDB.Session(&gorm.Session{NewDB: true}).Model(&database.Bill{}).
					Where("id = ?", bill.ID).Updates(tt.concurrent).Error)
			}))

			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set("token_type", "web3")
				c.Set("address", "0xOwnerBillLock")
			})
			router.PUT("/bills/:bill_id", UpdateBill)
			w := performBusinessJSONRequest(t, router, http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{
				"items": []map[string]any{{"id": line, "menu_item_id": "pasta", "name": "Pasta", "price": 40, "quantity": 2, "subtotal": 80}},
			})
			require.True(t, done)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())

			var stored database.Bill
			require.NoError(t, gormDB.First(&stored, bill.ID).Error)
			require.Equal(t, tt.wantTotal, stored.TotalAmount)
			if tt.wantCode == http.StatusOK {
				var body struct {
					Bill struct {
						TotalAmount float64 `json:"total_amount"`
					} `json:"bill"`
				}
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				require.InDelta(t, 70, body.Bill.TotalAmount, 0.001)
			}
		})
	}
}
