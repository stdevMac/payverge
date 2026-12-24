package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

// The food is with the guest, so the ticket must leave the kitchen screen. An
// order nobody accepted stays: accepting is what deducts its stock.
func TestDeliveredDelivery_FinishesTheKitchenOrder(t *testing.T) {
	for from, want := range map[database.OrderStatus]database.OrderStatus{
		database.OrderStatusApproved:   database.OrderStatusOrderDelivered,
		database.OrderStatusInKitchen:  database.OrderStatusOrderDelivered,
		database.OrderStatusOrderReady: database.OrderStatusOrderDelivered,
		database.OrderStatusPending:    database.OrderStatusPending,
	} {
		t.Run(string(from), func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			migrateOperationalAlerts(t, svc)
			_, order, delivery := seedDeliveryTriple(t, svc, businessID)
			require.NoError(t, svc.db.Model(&database.Order{}).Where("id = ?", order.ID).Update("status", from).Error)
			require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).
				Update("status", database.DeliveryStatusPreparing).Error)
			alert := database.OperationalAlert{
				BusinessID: businessID, AlertType: database.OperationalAlertTypeKitchenOrderReady,
				ResourceType: database.OperationalAlertResourceTypeOrder, ResourceID: int64(order.ID),
				Status: database.OperationalAlertStatusOpen, Priority: database.OperationalAlertPriorityUrgent,
				Title: "Kitchen order", LastEventAt: time.Now(),
			}
			require.NoError(t, svc.db.Create(&alert).Error)
			ch, _, cancel := events.GetHub().SubscribeWithReplayTopic(businessID, 0)
			defer cancel()

			require.NoError(t, svc.UpdateDeliveryStatus(delivery.ID, database.DeliveryStatusDelivered, nil, "staff:1"))

			require.NoError(t, svc.db.First(&order, order.ID).Error)
			require.Equal(t, want, order.Status)
			finished := want == database.OrderStatusOrderDelivered
			require.Equal(t, finished, countEventType(drainBusinessEvents(ch), "order.updated") == 1)
			require.NoError(t, svc.db.First(&alert, alert.ID).Error)
			require.Equal(t, finished, alert.Status == database.OperationalAlertStatusResolved)
		})
	}
}
