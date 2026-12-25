package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	print "github.com/stdevmac/payverge/backend/internal/services/print"
)

// The approval is saved whether or not the tablet waits for the answer, so the
// kitchen gets its ticket and its alert either way.
func TestUpdateOrderStatus_TicketAndAlertWhenTheTabletHangsUp(t *testing.T) {
	setupHandlerTestDB(t)
	business := createTestBusiness(t)
	bill := createTestBill(t, business.ID)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Printer{}, &database.PrintJob{}))
	require.NoError(t, db.Create(&database.Printer{
		BusinessID: business.ID, Name: "pass", Role: "kitchen", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)
	order := database.Order{
		BillID: bill.ID, BusinessID: business.ID, OrderNumber: "O-hang-up",
		Status: database.OrderStatusPending, CreatedBy: "guest",
		Items: `[{"id":"i1","menu_item_name":"Burger","price":10,"quantity":1,"subtotal":10}]`,
	}
	require.NoError(t, db.Create(&order).Error)

	prev := sharedPrintService
	SetSharedPrintService(print.NewService(db))
	defer SetSharedPrintService(prev)

	gone, hangUp := context.WithCancel(context.Background())
	hangUp()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{
		{Key: "id", Value: strconv.FormatUint(uint64(business.ID), 10)},
		{Key: "orderId", Value: strconv.FormatUint(uint64(order.ID), 10)},
	}
	c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"status":"approved"}`)).WithContext(gone)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("staff_email", "staff-1@example.com")
	UpdateOrderStatus(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var tickets, alerts int64
	require.NoError(t, db.Model(&database.PrintJob{}).
		Where("order_id = ? AND kind = ?", order.ID, database.PrintJobKindKitchen).Count(&tickets).Error)
	require.EqualValues(t, 1, tickets, "kitchen ticket")
	require.NoError(t, db.Model(&database.OperationalAlert{}).
		Where("resource_id = ? AND alert_type = ?", order.ID, database.OperationalAlertTypeKitchenOrderReady).Count(&alerts).Error)
	require.EqualValues(t, 1, alerts, "kitchen alert")
}
