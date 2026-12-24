package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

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
