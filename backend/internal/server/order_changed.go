package server

import (
	"context"
	"log"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	operational_alerts "github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

const (
	// OrderReadyNoticeKind is the inbox kind of "Food is ready".
	OrderReadyNoticeKind = "order.ready"
	// orderReadyNoticeMaxAge removes what nobody marked as served.
	orderReadyNoticeMaxAge = 12 * time.Hour
)

// afterOrderCancelled does what follows a saved cancellation, whichever way
// staff cancelled the order. Best effort: the cancellation stands. The caller
// still tells the bill's screens, with PublishBillAfterCancel.
func afterOrderCancelled(ctx context.Context, businessID, orderID, billID uint, reason, actor string) {
	alertSvc := operational_alerts.NewService(database.GetDB())
	if err := alertSvc.ResolveAlertForResource(ctx, businessID,
		database.OperationalAlertResourceTypeOrder, orderID,
		operational_alerts.Actor{Name: actor}, string(database.OrderStatusOrderCancelled)); err != nil {
		log.Printf("failed to resolve order operational alert on cancel: business_id=%d order_id=%d error=%v",
			businessID, orderID, err)
	}
	RemoveReadyFoodNotice(businessID, orderID)
	RecordVisitIfBillPaid(billID)
	publishOrderCancelledEvent(businessID, orderID, billID, reason, actor)
}

// RemoveReadyFoodNotice takes "Food is ready" for an order out of the staff
// inboxes and tells their screens.
func RemoveReadyFoodNotice(businessID, orderID uint) {
	gone, err := database.GetDBWrapper().DeleteOrderNotifications(businessID, OrderReadyNoticeKind, orderID, time.Now().Add(-orderReadyNoticeMaxAge))
	if err != nil {
		log.Printf("ready food notice: removal failed: order_id=%d error=%v", orderID, err)
		return
	}
	if len(gone) > 0 {
		events.GetHub().PublishJSON(businessID, "notification.new", map[string]interface{}{"staff_ids": gone})
	}
}

// publishOrderUpdated sends an order whose dishes changed to the kitchen and
// order screens, which know nothing about bill edits.
func publishOrderUpdated(orderID uint) {
	order, _, err := database.GetOrderByID(orderID)
	if err != nil {
		log.Printf("order.updated: load order %d: %v", orderID, err)
		return
	}
	if err := database.HydrateOrderSnapshotForWire(order); err != nil {
		log.Printf("order.updated snapshot hydrate failed: order_id=%d error=%v", order.ID, err)
		order.Items = ""
	}
	events.GetHub().PublishJSON(order.BusinessID, "order.updated", order)
}
