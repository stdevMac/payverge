package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

// The guests at the table follow their order on their phones, so every step the
// staff take must reach the table's stream, not only the end of the bill.
func TestUpdateOrderStatus_TellsTheTablesGuests(t *testing.T) {
	setupHandlerTestDB(t)
	biz := createTestBusiness(t)
	bill := createTestBill(t, biz.ID)
	bill.TableID = 7
	require.NoError(t, database.GetDB().Model(bill).Update("table_id", bill.TableID).Error)
	items, err := json.Marshal([]database.OrderItem{{ID: "i1", MenuItemName: "Burger", Price: 10, Quantity: 1, Subtotal: 10}})
	require.NoError(t, err)
	order := &database.Order{
		BillID: bill.ID, BusinessID: biz.ID, OrderNumber: "O-stream",
		Status: database.OrderStatusPending, CreatedBy: "guest", Items: string(items),
	}
	require.NoError(t, database.GetDB().Create(order).Error)
	stream, stop, err := events.GetTableHub().Subscribe(bill.TableID, biz.ID, "192.0.2.1")
	require.NoError(t, err)
	defer stop()

	for _, status := range []database.OrderStatus{
		database.OrderStatusApproved,
		database.OrderStatusInKitchen,
		database.OrderStatusOrderCancelled,
	} {
		body, err := json.Marshal(UpdateOrderStatusRequest{Status: status, Reason: "Sold out"})
		require.NoError(t, err)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{
			{Key: "id", Value: fmt.Sprint(biz.ID)},
			{Key: "orderId", Value: fmt.Sprint(order.ID)},
		}
		c.Request = httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("staff_email", "staff-1@example.com")
		c.Set("role", "owner")
		UpdateOrderStatus(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		select {
		case <-stream:
		case <-time.After(time.Second):
			assert.Failf(t, "the guest table stream was not told", "status %s", status)
		}
	}
}
