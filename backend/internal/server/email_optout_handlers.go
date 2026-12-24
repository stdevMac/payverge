package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
	"github.com/stdevmac/payverge/backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// UnsubscribeMarketingEmail is the tokenized, no-auth marketing opt-out
// (P2-10). POST target of the RFC-8058 List-Unsubscribe header AND of the
// public /unsubscribe page's confirm button. The page promises only billing and
// account-critical mail afterwards, so it records the opt-out for the address,
// which may belong to no account, and flips users.email_enabled and
// users.reports_enabled (the daily briefing) off for the accounts of
// accountsForEmail. security_enabled marks the choice as made (see
// NotificationPreferences.NeverChosen). Idempotent;
// 200 regardless of whether an account exists (no account-existence oracle).
func UnsubscribeMarketingEmail(c *gin.Context) {
	saveMarketingChoice(c, true, emails.RecordMarketingOptOut,
		map[string]any{"email_enabled": false, "reports_enabled": false, "security_enabled": true})
}

// ResubscribeMarketingEmail undoes UnsubscribeMarketingEmail with the same
// token and for the same accounts: the way back for a venue address that belongs
// to no account, and for an owner, since no settings screen has this switch.
// email_enabled and updates_enabled both go on because accounts where they differ
// count as opted out (services.DropMarketingOptOuts).
func ResubscribeMarketingEmail(c *gin.Context) {
	saveMarketingChoice(c, false, emails.ClearMarketingOptOut,
		map[string]any{"email_enabled": true, "updates_enabled": true, "reports_enabled": true})
}

func saveMarketingChoice(c *gin.Context, unsubscribed bool, record func(*gorm.DB, string) error, preferences map[string]any) {
	email, err := emails.ParseUnsubscribeToken(c.Query("token"), time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired unsubscribe link"})
		return
	}
	if err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		if err := record(tx, email); err != nil {
			return err
		}
		return accountsForEmail(tx, email).Updates(preferences).Error
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"unsubscribed": unsubscribed, "email": maskEmailForDisplay(email)})
}

// accountsForEmail selects EVERY account with the email case-insensitively —
// conservative and deterministic (see marketingEmailOptedOut) — and the owner of
// every venue whose contact email it is, because venue mail goes to that address
// but follows the owner's preferences.
func accountsForEmail(db *gorm.DB, email string) *gorm.DB {
	email = strings.ToLower(email)
	venues := func(column string) *gorm.DB {
		return db.Model(&database.Business{}).Select(column).Where("LOWER(email) = ?", email)
	}
	return db.Model(&database.User{}).
		Where("LOWER(email) = ?", email).
		Or("id IN (?)", venues("user_id").Where("user_id IS NOT NULL")).
		Or("address IN (?)", venues("LOWER(owner_address)").Where("COALESCE(user_id, 0) = 0 AND owner_address <> ''"))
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
	// Counted as marketing sends do, so an opt-out made before 1.2.0, which is
	// stored on the account only, shows too.
	optedOut, err := services.DropMarketingOptOuts(c.Request.Context(), map[string]string{email: ""})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"email": maskEmailForDisplay(email), "unsubscribed": optedOut > 0})
}

// maskEmailForDisplay keeps the first rune + domain: "o***@example.com".
func maskEmailForDisplay(email string) string {
	at := strings.Index(email, "@")
	if at <= 0 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}
