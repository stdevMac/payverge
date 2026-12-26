package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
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
