package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// tellStaffOnce tells the table and the staff about a stored guest order, unless
// an earlier request did.
func tellStaffOnce(c *gin.Context, result *services.GuestCheckoutResult, business *database.Business) {
	if !claimGuestOrderAnnouncement(c, result) {
		return
	}
	_ = events.NotifyTableBillChangedByBillID(database.GetDB(), result.Bill.ID)
	if result.Bill.Status == database.BillStatusPaid {
		RecordVisitIfBillPaid(result.Bill.ID)
	}
	told := *result // the answer to the phone stays as it is
	announceGuestOrder(c, &told, business)
	emitGuestOrderPlaced(business.BusinessId, len(result.Quote.Lines))
}

// guestCheckoutResponse is what the phone gets for a stored order.
func guestCheckoutResponse(result *services.GuestCheckoutResult, business *database.Business) gin.H {
	// GuestCheckoutService loads the bill with a plain read on both the
	// fresh and the replay path, and Bill.Currency is gorm:"-", so the
	// serialized bill would claim USD on an ARS venue. The business this
	// route already resolved owns the bill by construction (checkout
	// rejects a bill from another business), so stamp the label here
	// rather than widening the checkout read (#852).
	if result.Bill.Currency == "" {
		result.Bill.Currency = database.BusinessBillingCurrency(business)
	}
	if result.Order.Currency == "" {
		result.Order.Currency = database.BusinessBillingCurrency(business)
	}
	return gin.H{
		"bill":      buildPublicGuestBillResponse(&result.Bill),
		"order":     result.Order,
		"quote":     serializeOrderQuote(services.OrderQuoteProjection{Quote: result.Quote}),
		"replay":    result.Replay,
		"duplicate": result.Replay,
	}
}

// respondPreviousGuestOrderPlaced answers a changed cart whose earlier order did
// arrive after all: with that order, so that the page can show it.
func respondPreviousGuestOrderPlaced(c *gin.Context, placed *services.PreviousOrderPlacedError, business *database.Business) {
	body := gin.H{}
	if placed.Previous != nil {
		tellStaffOnce(c, placed.Previous, business)
		body = guestCheckoutResponse(placed.Previous, business)
	}
	body["code"] = services.OrderErrCodePreviousPlaced
	body["error"] = "Your earlier order was placed. Nothing new was ordered."
	body["request_id"] = placed.RequestID
	c.JSON(http.StatusConflict, body)
}
