package handlers

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

func respondGuestBillNotPayable(c *gin.Context) {
	server.RespondWithError(c, http.StatusConflict, "payment_failed", "This bill is no longer accepting payments")
}

func respondGuestCryptoPaused(c *gin.Context) {
	server.RespondWithError(c, http.StatusConflict, "crypto_payments_paused", "USDC is unavailable for this bill right now. Choose another way to pay.")
}

// ReportCryptoQuoteSubmitted is called by the guest page right before it opens
// the wallet for a quote, and again with refused when the guest said no there.
// In between, the bill keeps room for the transfer, so opening is refused when
// the quote does not fit beside what others reserved. The signed quote token is the proof that the caller was given the quote.
// POST /api/v1/guest/bill/:bill_token/crypto-quote/submitted
func (h *PaymentHandler) ReportCryptoQuoteSubmitted(c *gin.Context) {
	var req struct {
		QuoteToken string `json:"quote_token" binding:"required,max=4096"`
		Refused    bool   `json:"refused"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		server.RespondBindError(c, err)
		return
	}
	bill, err := h.getGuestBillByToken(c)
	if err != nil {
		server.RespondWithError(c, http.StatusNotFound, server.ErrCodeBusinessNotFound, "Bill not found")
		return
	}
	now := time.Now()
	claims, err := parseCryptoQuote(req.QuoteToken, h.quoteSecret, now)
	switch {
	case errors.Is(err, errQuoteExpired):
		respondGuestCryptoQuoteExpired(c)
		return
	case err != nil || claims.QuoteID == 0 || claims.BillID != bill.ID:
		server.RespondWithError(c, http.StatusBadRequest, "quote_invalid", "Payment quote does not match this bill")
		return
	}
	switch err := database.SetCryptoPaymentQuoteSubmitted(claims.QuoteID, bill.ID, !req.Refused, now); {
	case err == nil:
		c.Status(http.StatusNoContent)
	case errors.Is(err, database.ErrBillNotPayable):
		// The same code as when the quote does not fit: trying again cannot help.
		server.RespondWithError(c, http.StatusConflict, "bill_not_payable", "This bill is no longer accepting payments")
	case errors.Is(err, database.ErrCryptoQuotesPaused):
		respondGuestCryptoPaused(c)
	case errors.Is(err, database.ErrCryptoQuoteUnavailable):
		respondGuestCryptoQuoteExpired(c)
	case respondGuestPaymentRefused(c, err):
	default:
		log.Printf("crypto quote %d of bill %d: failed to note the wallet: %v", claims.QuoteID, bill.ID, err)
		server.RespondWithError(c, http.StatusServiceUnavailable, "", "Payment quote unavailable")
	}
}

func respondGuestCryptoQuoteExpired(c *gin.Context) {
	server.RespondWithError(c, http.StatusBadRequest, "crypto_quote_expired", "Payment quote expired. Please start the payment again.")
}
