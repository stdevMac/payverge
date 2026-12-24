package server

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
	"github.com/stdevmac/payverge/backend/internal/structs"
)

// UpdateNotificationPreferencesRequest represents the request body for updating notification preferences
type UpdateNotificationPreferencesRequest struct {
	Preferences structs.NotificationPreferences `json:"preferences" binding:"required"`
}

// UpdateNotificationPreferences updates a user's email notification preferences
func UpdateNotificationPreferences(c *gin.Context) {
	var request UpdateNotificationPreferencesRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		RespondBindError(c, err)
		return
	}

	user, err := resolveNotificationUser(c)
	if err != nil {
		return
	}

	// Everything off is a choice once it is saved, not an untouched account.
	if request.Preferences.NeverChosen() {
		request.Preferences.SecurityEnabled = true
	}

	// Update user's notification preferences
	if err := database.UpdateNotificationPreferences(user, request.Preferences); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update notification preferences"})
		return
	}

	// Turning email back on takes back an earlier unsubscribe. No screen offers
	// this switch; people use the unsubscribe page (ResubscribeMarketingEmail).
	if prefs := request.Preferences; user.Email != "" && prefs.EmailEnabled && prefs.UpdatesEnabled && !user.NotificationPreferences.EmailEnabled {
		if err := emails.ClearMarketingOptOut(database.GetDB(), user.Email); err != nil {
			log.Printf("Error clearing marketing opt-out: %v", err)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "Notification preferences updated successfully",
		"address":     user.Address,
		"preferences": request.Preferences,
	})
}

// GetNotificationPreferences retrieves a user's notification preferences
func GetNotificationPreferences(c *gin.Context) {
	user, err := resolveNotificationUser(c)
	if err != nil {
		return
	}

	// An untouched account gets the daily briefing, so its switch reads on.
	if user.NotificationPreferences.NeverChosen() {
		user.NotificationPreferences.ReportsEnabled = true
	}

	c.JSON(http.StatusOK, gin.H{
		"address":     user.Address,
		"preferences": user.NotificationPreferences,
	})
}

// resolveNotificationUser finds the authenticated user by user_id or address.
// Staff sessions are valid but have no user account, hence no account email
// preferences: that is a 403, not a 401 that clients answer with a token refresh.
func resolveNotificationUser(c *gin.Context) (structs.User, error) {
	if c.GetString("token_type") == "staff" {
		RespondWithError(c, http.StatusForbidden, ErrCodeForbidden, "Staff accounts have no email notification preferences")
		return structs.User{}, http.ErrAbortHandler
	}

	if userID, exists := c.Get("user_id"); exists {
		var uid uint
		switch v := userID.(type) {
		case uint:
			uid = v
		case float64:
			uid = uint(v)
		case int:
			uid = uint(v)
		case int64:
			uid = uint(v)
		}
		if uid > 0 {
			user, err := database.GetUserByID(uid)
			if err == nil {
				return user, nil
			}
			log.Printf("Error getting user by ID %d: %v", uid, err)
		}
	}

	if address, exists := c.Get("address"); exists {
		if addressStr, ok := address.(string); ok {
			lowercaseAddr := strings.ToLower(addressStr)
			user, err := database.GetUserByAddress(lowercaseAddr)
			if err == nil {
				return user, nil
			}
			log.Printf("Error getting user by address %s: %v", lowercaseAddr, err)
		}
	}

	c.JSON(http.StatusUnauthorized, gin.H{"error": "Could not identify user from token"})
	return structs.User{}, http.ErrAbortHandler
}
