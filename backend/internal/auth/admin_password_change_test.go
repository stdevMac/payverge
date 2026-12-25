package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/structs"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// A platform admin keeps the rule of the setup wherever the password changes.
// Everybody else keeps the ordinary one.
func TestAdminPasswordRuleOnChangeAndResetLink(t *testing.T) {
	h, db := newChangePasswordHandler(t)
	seedVerifiedUser(t, db, "admin@example.com", "Correct-Horse-1")
	var user database.User
	require.NoError(t, db.First(&user).Error)
	require.NoError(t, db.Model(&user).Update("role", string(structs.RoleAdmin)).Error)
	require.NoError(t, db.Model(&UserAuth{}).Where("1 = 1").Updates(map[string]any{
		"reset_token": HashToken("link"), "reset_expiry": time.Now().Add(time.Hour),
	}).Error)
	_, token := signedInSession(t, &user.ID, "email", "")
	reset := func(password string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/password/reset", strings.NewReader(`{"token":"link","new_password":"`+password+`"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h.ResetPassword(c)
		return w
	}

	for _, weak := range []string{"Short-Pw-1", "Change-Me-Please-9", "aaaaaaaaaaaaaaaa"} {
		for name, w := range map[string]*httptest.ResponseRecorder{
			"form": changePassword(h, user.ID, "", token, "Correct-Horse-1", weak),
			"link": reset(weak),
		} {
			require.Equal(t, http.StatusBadRequest, w.Code, name+" "+weak)
			require.Contains(t, w.Body.String(), `"reason":"admin_password"`, name+" "+weak)
		}
	}
	// A wrong current password learns nothing about the account.
	w := changePassword(h, user.ID, "", token, "wrong", "Short-Pw-1")
	require.Contains(t, w.Body.String(), "current_password_wrong")

	// The refused tries used up neither the password nor the link.
	_, err := h.authService.LoginWithEmail("admin@example.com", "Correct-Horse-1")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, reset("Violet-Tram-Ladder-7").Code)
	_, token = signedInSession(t, &user.ID, "email", "")
	require.Equal(t, http.StatusOK, changePassword(h, user.ID, "", token, "Violet-Tram-Ladder-7", "Copper-Window-Rain-3").Code)

	require.NoError(t, db.Model(&user).Update("role", "user").Error)
	_, token = signedInSession(t, &user.ID, "email", "")
	require.Equal(t, http.StatusOK, changePassword(h, user.ID, "", token, "Copper-Window-Rain-3", "Short-Pw-1").Code)
}
