package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/structs"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// A staff session is authenticated but has no user account, so it has no email
// preferences. A 401 would make the client refresh a token that is fine.
func TestNotificationPreferencesForbiddenForStaff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/inside/settings/notifications", nil)
	c.Set("token_type", "staff")
	c.Set("staff_id", uint(7))
	c.Set("staff_role", "manager")

	GetNotificationPreferences(c)

	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), ErrCodeForbidden)
}

// An account from before preferences had defaults has everything off but gets
// the daily briefing. Its switch must read on, and switching it off must stick.
func TestNotificationPreferencesUntouchedAccountCanTurnReportsOff(t *testing.T) {
	db := setupOptoutTestDB(t)
	require.NoError(t, db.Create(&database.User{ID: 7, Email: "owner@example.com"}).Error)
	gin.SetMode(gin.TestMode)
	call := func(handler gin.HandlerFunc, method, body string) structs.NotificationPreferences {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/inside/settings/notifications", strings.NewReader(body))
		c.Set("user_id", uint(7))
		handler(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var res struct {
			Preferences structs.NotificationPreferences `json:"preferences"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		return res.Preferences
	}

	shown := call(GetNotificationPreferences, http.MethodGet, "")
	require.True(t, shown.ReportsEnabled)

	// The page sends the whole record back with one switch changed.
	shown.ReportsEnabled = false
	body, err := json.Marshal(UpdateNotificationPreferencesRequest{Preferences: shown})
	require.NoError(t, err)
	call(UpdateNotificationPreferences, http.MethodPut, string(body))

	require.False(t, call(GetNotificationPreferences, http.MethodGet, "").ReportsEnabled)
	var user database.User
	require.NoError(t, db.First(&user, 7).Error)
	require.False(t, user.NotificationPreferences.ReportsEnabled)
	require.False(t, user.NotificationPreferences.NeverChosen(), "the briefing would still be sent")
}
