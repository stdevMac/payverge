package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// Tables that are merged again and again keep a delivery from being called off.
// That is nobody's mistake and no server error: the dashboard says to try again.
func TestCallingOffADeliveryWhoseBillKeepsMoving(t *testing.T) {
	setupHandlerTestDB(t)
	business := createTestBusiness(t)
	bill := createTestBill(t, business.ID)
	delivery := createTestDeliveryOrder(t, business.ID, bill.ID)
	claimTestDelivery(t, business.ID, delivery.ID, 9)
	require.NoError(t, database.GetDB().Callback().Query().After("gorm:query").Register("test:merge", func(tx *gorm.DB) {
		if read, ok := tx.Statement.Dest.(*database.DeliveryOrder); ok && len(tx.Statement.Selects) == 2 && tx.Statement.Selects[1] == "bill_id" {
			read.BillID += 100
		}
	}))
	handler := NewDeliveryHandler(services.NewDeliveryService(database.GetDB(), nil))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("staff_id", uint(9))
		c.Set("staff_name", "Test Staff")
		c.Set("staff_role", "server")
	})
	router.POST("/businesses/:id/deliveries/:delivery_id/cancel", handler.CancelDeliveryOrder)
	router.PUT("/businesses/:id/deliveries/:delivery_id/status", handler.UpdateDeliveryStatus)
	path := fmt.Sprintf("/businesses/%d/deliveries/%d", business.ID, delivery.ID)
	for _, call := range []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, path + "/cancel", map[string]any{"reason": "closed"}},
		{http.MethodPut, path + "/status", map[string]any{"status": "failed"}},
	} {
		w := performPaymentRegressionRequest(t, router, call.method, call.path, call.body)
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "delivery_moved")
		require.Contains(t, w.Body.String(), "try again")
	}
}

func TestVoidBillHandlerWithADelivery(t *testing.T) {
	setupPaymentRegressionDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Order{}, &database.DeliveryOrder{}, &database.DeliveryDriver{},
		&database.DeliveryStatusHistory{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	service := services.NewDeliveryService(database.GetDB(), nil)
	database.SetDeliveryCalledOffPublisher(service.DeliveryCalledOffWithBill)
	t.Cleanup(func() { database.SetDeliveryCalledOffPublisher(nil) })
	business := createPaymentRegressionBusiness(t, "void-delivery", nil, "")
	bill := createPaymentRegressionBill(t, business.ID, 50)
	delivery := createTestDeliveryOrder(t, business.ID, bill.ID)
	require.NoError(t, database.GetDB().Model(delivery).UpdateColumn("status", database.DeliveryStatusInTransit).Error)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", business.OwnerAddress)
	})
	router.POST("/inside/bills/:bill_id/void", NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil).VoidBill)
	path, body := fmt.Sprintf("/inside/bills/%d/void", bill.ID), map[string]any{"reason": "guest left"}

	w := performPaymentRegressionRequest(t, router, http.MethodPost, path, body)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "bill_void_delivery_out")

	require.NoError(t, database.GetDB().Model(delivery).UpdateColumn("status", database.DeliveryStatusAssigned).Error)
	told, _, stop := events.GetHub().SubscribeWithReplayTopic(business.ID, 0)
	defer stop()
	w = performPaymentRegressionRequest(t, router, http.MethodPost, path, body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 1, countHubEvents(drainHubEvents(told), "delivery.cancelled"))
}
