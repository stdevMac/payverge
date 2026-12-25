package server

import (
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/middleware"
	"github.com/stdevmac/payverge/backend/internal/services"

	"github.com/gin-gonic/gin"
)

type validatePromoRequest struct {
	Code string `json:"code" binding:"required"`
}

// respondPromoLookupFailed answers 500, so the guest is told to try again and
// not that a valid code is wrong.
func respondPromoLookupFailed(c *gin.Context, err error) {
	log.Printf("validate promo code: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not check the code"})
}

// ValidatePromoCode validates a guest-supplied promo code against active offers
// for the business that owns the table identified by the :code route param.
func ValidatePromoCode(c *gin.Context) {
	tableCode := c.Param("code")

	var req validatePromoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondBindError(c, err)
		return
	}

	db := database.GetDB()

	var table database.Table
	if err := db.Where("table_code = ? AND is_active = ?", tableCode, true).First(&table).Error; err != nil {
		if !database.IsRecordNotFound(err) {
			respondPromoLookupFailed(c, err)
			return
		}
		middleware.MarkUnknownGuestCode(c)
		c.JSON(http.StatusNotFound, gin.H{"error": "Table not found"})
		return
	}

	// Match sibling guest routes: don't serve promo lookups on a suspended or closed business.
	business, err := database.GetBusinessByID(table.BusinessID)
	if err != nil && err.Error() != "business not found" {
		respondPromoLookupFailed(c, err)
		return
	}
	if err != nil || business == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Business not found"})
		return
	}
	if !database.IsBusinessOperational(business) {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "This business is not currently accepting orders",
			"code":  services.OrderErrCodeBusinessUnavailable,
		})
		return
	}

	now := time.Now().UTC()
	code := strings.TrimSpace(strings.ToUpper(req.Code))

	var candidates []database.Offer
	result := db.Where(
		"business_id = ? AND UPPER(code) = ? AND is_active = ? AND (start_date IS NULL OR start_date <= ?) AND (end_date IS NULL OR end_date >= ?)",
		table.BusinessID, code, true, now, now,
	).Order("id").Find(&candidates)
	if result.Error != nil {
		respondPromoLookupFailed(c, result.Error)
		return
	}
	// The weekday and time window must match too, or the guest is told a code
	// works that pricing then ignores.
	candidates = database.FilterOffersActiveAt(candidates, database.ScheduleNow(), business.Timezone)

	if len(candidates) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Invalid or expired code"})
		return
	}
	offer := candidates[0]

	c.JSON(http.StatusOK, gin.H{
		"offer": gin.H{
			"id":             offer.ID,
			"name":           offer.Name,
			"discount_type":  offer.DiscountType,
			"discount_value": offer.DiscountValue,
			"applicable_to":  offer.ApplicableTo,
			"target_id":      offer.TargetID,
		},
	})
}
