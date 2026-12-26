package server

import (
	"errors"
	"log"
	"net/http"

	"github.com/stdevmac/payverge/backend/internal/middleware"
	"github.com/stdevmac/payverge/backend/internal/services"

	"github.com/gin-gonic/gin"
)

// respondGuestOrderValidationError maps pricing/validation failures from the
// promotion engine onto the structured guest error contract: existing JSON
// error body + machine-readable "code" the guest FE translates (Stage 3 G-1).
// Untyped errors keep the legacy {"error": ...} shape with no code.
func respondGuestOrderValidationError(c *gin.Context, err error) {
	var ve *services.OrderValidationError
	if errors.As(err, &ve) {
		// Closed Mode / ordering toggles are conflicts with the dining room state
		// (not form validation) — 409 matches guest FE handling for paused orders.
		status := http.StatusBadRequest
		if ve.Code == services.OrderErrCodeBusinessClosed ||
			ve.Code == services.OrderErrCodeOrderingDisabled ||
			ve.Code == services.OrderErrCodeBillNotOpen ||
			ve.Code == services.OrderErrCodeBillPaymentInProgress ||
			ve.Code == services.OrderErrCodeReplaced {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"error": ve.Message, "code": ve.Code})
		return
	}
	var unconfirmed *services.GuestCheckoutUnconfirmedError
	if errors.As(err, &unconfirmed) {
		log.Printf("guest order outcome unknown: %v", unconfirmed)
		middleware.AllowPublicServerError(c, middleware.PublicServerErrorOrderUnconfirmed)
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "We could not confirm your order. It may have been placed.",
			"code":  services.GuestCheckoutUnconfirmedCode,
		})
		return
	}
	// Never surface raw internals to guests.
	c.JSON(http.StatusBadRequest, gin.H{
		"error": "Please check the form and try again.",
		"code":  ErrCodeInvalidInput,
	})
}
