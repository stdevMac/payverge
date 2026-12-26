package server

import (
	"log"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

// guestOrderAnnounceGrace is how long a request that claimed the announcement may
// take to raise the alert.
const guestOrderAnnounceGrace = 30 * time.Second

// orderHasNewAlert reports whether staff were told about the order. When that
// cannot be read it says yes: the phone's next try asks again.
func orderHasNewAlert(c *gin.Context, order database.Order) bool {
	raised, err := operational_alerts.NewService(database.GetDB()).OrderNewAlertExists(c.Request.Context(), order.BusinessID, order.ID)
	if err != nil {
		log.Printf("failed to check the alert of guest order: business_id=%d order_id=%d error=%v", order.BusinessID, order.ID, err)
		return true
	}
	return raised
}

// claimGuestOrderAnnouncement decides which request tells staff about a stored
// guest order. The first one that sets announced_at does, whether it stored the
// order or is the phone's next try after the first request got lost, so staff
// hear of every order once. A claim that raised no alert was lost with the server
// that made it, and a later try takes it over.
func claimGuestOrderAnnouncement(c *gin.Context, result *services.GuestCheckoutResult) bool {
	order := result.Order
	if order.Status != database.OrderStatusPending {
		return false
	}
	now := time.Now()
	abandoned := now.Add(-guestOrderAnnounceGrace)
	if order.AnnouncedAt != nil && (!order.AnnouncedAt.Before(abandoned) || orderHasNewAlert(c, order)) {
		return false
	}
	ctx, cancel := database.Detached(c.Request.Context(), database.DetachedStepLimit)
	defer cancel()
	claim := database.GetDB().WithContext(ctx).Exec( // Exec opens no transaction of its own
		"UPDATE orders SET announced_at = ? WHERE id = ? AND (announced_at IS NULL OR announced_at < ?)", now, order.ID, abandoned)
	if claim.Error != nil {
		log.Printf("failed to claim the announcement of guest order: business_id=%d order_id=%d error=%v", order.BusinessID, order.ID, claim.Error)
		// Twice is better than never for a new order; a replay is tried again.
		return !result.Replay
	}
	return claim.RowsAffected == 1
}

// forgetGuestOrderAnnouncement lets the next request with the same id announce
// the order again.
func forgetGuestOrderAnnouncement(c *gin.Context, orderID uint) {
	ctx, cancel := database.Detached(c.Request.Context(), database.DetachedStepLimit)
	defer cancel()
	if err := database.GetDB().WithContext(ctx).Model(&database.Order{}).
		Where("id = ?", orderID).UpdateColumn("announced_at", nil).Error; err != nil {
		log.Printf("failed to reset the announcement of guest order: order_id=%d error=%v", orderID, err)
	}
}
