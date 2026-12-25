package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	seedVerifiedUser(t, db, "admin@example.com", firstPassword)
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
		body, _ := json.Marshal(map[string]string{"token": "link", "new_password": password})
		c.Request = httptest.NewRequest(http.MethodPost, "/password/reset", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		h.ResetPassword(c)
		return w
	}

	for _, weak := range []string{shortPassword, "Change-Me-Please-9", "aaaaaaaaaaaaaaaa"} {
		for name, w := range map[string]*httptest.ResponseRecorder{
			"form": changePassword(h, user.ID, "", token, firstPassword, weak),
			"link": reset(weak),
		} {
			require.Equal(t, http.StatusBadRequest, w.Code, name+" "+weak)
			require.Contains(t, w.Body.String(), `"reason":"admin_password"`, name+" "+weak)
		}
	}
	// A wrong current password learns nothing about the account.
	w := changePassword(h, user.ID, "", token, "wrong", shortPassword)
	require.Contains(t, w.Body.String(), "current_password_wrong")

	// The refused tries used up neither the password nor the link.
	_, err := h.authService.LoginWithEmail("admin@example.com", firstPassword)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, reset(resetPassword).Code)
	_, token = signedInSession(t, &user.ID, "email", "")
	require.Equal(t, http.StatusOK, changePassword(h, user.ID, "", token, resetPassword, nextPassword).Code)

	require.NoError(t, db.Model(&user).Update("role", "user").Error)
	_, token = signedInSession(t, &user.ID, "email", "")
	require.Equal(t, http.StatusOK, changePassword(h, user.ID, "", token, nextPassword, shortPassword).Code)
}
