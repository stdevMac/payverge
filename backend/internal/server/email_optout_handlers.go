package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// UnsubscribeMarketingEmail is the tokenized, no-auth marketing opt-out
// (P2-10). POST target of the RFC-8058 List-Unsubscribe header AND of the
// public /unsubscribe page's confirm button. It records the opt-out for the
// address, which may belong to no account, and flips users.email_enabled off
// for EVERY account matching the token's email case-insensitively —
// conservative and deterministic (see marketingEmailOptedOut). Idempotent;
// 200 regardless of whether an account exists (no account-existence oracle).
func UnsubscribeMarketingEmail(c *gin.Context) {
	email, err := emails.ParseUnsubscribeToken(c.Query("token"), time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired unsubscribe link"})
		return
	}
	if err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		if err := emails.RecordMarketingOptOut(tx, email); err != nil {
			return err
		}
		return tx.Model(&database.User{}).
			Where("LOWER(email) = ?", strings.ToLower(email)).
			Update("email_enabled", false).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"unsubscribed": true, "email": maskEmailForDisplay(email)})
}

// ResubscribeMarketingEmail undoes UnsubscribeMarketingEmail with the same
// token: the way back for a venue address that belongs to no account, and for an
// owner, since no settings screen has this switch. Both flags go on because
// accounts where they differ count as opted out (services.DropMarketingOptOuts).
func ResubscribeMarketingEmail(c *gin.Context) {
	email, err := emails.ParseUnsubscribeToken(c.Query("token"), time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired unsubscribe link"})
		return
	}
	if err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		if err := emails.ClearMarketingOptOut(tx, email); err != nil {
			return err
		}
		return tx.Model(&database.User{}).
			Where("LOWER(email) = ?", strings.ToLower(email)).
			Updates(map[string]any{"email_enabled": true, "updates_enabled": true}).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"unsubscribed": false, "email": maskEmailForDisplay(email)})
}

// GetUnsubscribeStatus validates a token for the public /unsubscribe page and
// returns the masked address it would opt out, and whether that was done
// already. Read-only.
func GetUnsubscribeStatus(c *gin.Context) {
	email, err := emails.ParseUnsubscribeToken(c.Query("token"), time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired unsubscribe link"})
		return
	}
	optedOut, err := emails.MarketingOptOuts(c.Request.Context(), database.GetDB(), []string{email})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"email": maskEmailForDisplay(email), "unsubscribed": len(optedOut) > 0})
}

// maskEmailForDisplay keeps the first rune + domain: "o***@example.com".
func maskEmailForDisplay(email string) string {
	at := strings.Index(email, "@")
	if at <= 0 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}
