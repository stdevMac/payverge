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
// public /unsubscribe page's confirm button. The page promises only billing and
// account-critical mail afterwards, so it flips users.email_enabled and
// users.reports_enabled (the daily briefing) off
// for EVERY account matching the token's email case-insensitively —
// conservative and deterministic (see marketingEmailOptedOut) — and for the
// owner of every venue whose contact email it is, because venue mail goes to
// that address but follows the owner's preferences. security_enabled marks the
// choice as made (see NotificationPreferences.NeverChosen). Idempotent;
// 200 regardless of whether an account exists (no account-existence oracle).
func UnsubscribeMarketingEmail(c *gin.Context) {
	email, err := emails.ParseUnsubscribeToken(c.Query("token"), time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired unsubscribe link"})
		return
	}
	email = strings.ToLower(email)
	db := database.GetDB()
	venues := func(column string) *gorm.DB {
		return db.Model(&database.Business{}).Select(column).Where("LOWER(email) = ?", email)
	}
	if err := db.Model(&database.User{}).
		Where("LOWER(email) = ?", email).
		Or("id IN (?)", venues("user_id").Where("user_id IS NOT NULL")).
		Or("address IN (?)", venues("LOWER(owner_address)").Where("COALESCE(user_id, 0) = 0 AND owner_address <> ''")).
		Updates(map[string]any{"email_enabled": false, "reports_enabled": false, "security_enabled": true}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"unsubscribed": true, "email": maskEmailForDisplay(email)})
}

// GetUnsubscribeStatus validates a token for the public /unsubscribe page and
// returns the masked address it would opt out. Read-only.
func GetUnsubscribeStatus(c *gin.Context) {
	email, err := emails.ParseUnsubscribeToken(c.Query("token"), time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired unsubscribe link"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"email": maskEmailForDisplay(email)})
}

// maskEmailForDisplay keeps the first rune + domain: "o***@example.com".
func maskEmailForDisplay(email string) string {
	at := strings.Index(email, "@")
	if at <= 0 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}
