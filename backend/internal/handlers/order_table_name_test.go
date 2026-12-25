package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func createOrderAtTable(t testing.TB, billID uint) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(CreateOrderRequest{BillID: billID, Items: []CreateOrderItemRequest{{MenuItemName: "Burger", Quantity: 1, Price: 10}}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: "1"}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	NewOrderHandler(nil).CreateOrder(c)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	return w
}

// orderTableBill seeds a venue with a menu and an open bill at one table.
func orderTableBill(t testing.TB) *database.Bill {
	t.Helper()
	setupHandlerTestDB(t)
	biz := createTestBusiness(t)
	menu, err := json.Marshal([]database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{{ID: "burger", Name: "Burger", Price: 10, IsAvailable: true}}}})
	require.NoError(t, err)
	db := database.GetDB()
	require.NoError(t, db.Create(&database.Menu{BusinessID: biz.ID, Categories: string(menu), IsActive: true, Version: 1}).Error)
	table := &database.Table{BusinessID: biz.ID, Name: "Terrace 4", TableCode: "T-4", IsActive: true}
	require.NoError(t, db.Create(table).Error)
	bill := &database.Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: "B-table", Status: database.BillStatusOpen, Items: "[]"}
	require.NoError(t, db.Create(bill).Error)
	return bill
}

// The kitchen may not list tables, so a new order has to name its table.
func TestCreateOrder_NamesTheTable(t *testing.T) {
	bill := orderTableBill(t)
	db := database.GetDB()
	var tableReads []string
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:table_reads", func(tx *gorm.DB) {
		if sql := tx.Statement.SQL.String(); strings.Contains(sql, "tables") {
			tableReads = append(tableReads, sql)
		}
	}))
	var answer OrderResponse
	require.NoError(t, json.Unmarshal(createOrderAtTable(t, bill.ID).Body.Bytes(), &answer))
	require.Equal(t, "Terrace 4", answer.Order.Bill.Table.Name)
	require.Len(t, tableReads, 1)
	require.NotContains(t, tableReads[0], "SELECT *", "only the name is read")
}

func BenchmarkCreateOrderAtTableSQLite(b *testing.B) {
	bill := orderTableBill(b)
	db := database.GetDB()
	db.Logger = db.Logger.LogMode(logger.Silent)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		createOrderAtTable(b, bill.ID)
	}
}
