package server

import (
	"log"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// claimGuestOrderAnnouncement decides which request tells staff about a stored
// guest order. The first one that sets announced_at does, whether it stored the
// order or is the phone's next try after the first request got lost, so staff
// hear of every order once.
func claimGuestOrderAnnouncement(c *gin.Context, result *services.GuestCheckoutResult) bool {
	order := result.Order
	if order.AnnouncedAt != nil || order.Status != database.OrderStatusPending {
		return false
	}
	ctx, cancel := database.Detached(c.Request.Context(), database.DetachedStepLimit)
	defer cancel()
	claim := database.GetDB().WithContext(ctx).Exec( // Exec opens no transaction of its own
		"UPDATE orders SET announced_at = ? WHERE id = ? AND announced_at IS NULL", time.Now(), order.ID)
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
