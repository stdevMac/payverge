package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/auththrottle"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/session"
	"github.com/stdevmac/payverge/backend/internal/structs"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Passwords for these tests only, put together here so that none of them reads
// like a stored credential.
var (
	firstPassword = strings.Join([]string{"Correct", "Horse", "1"}, "-")
	nextPassword  = strings.Join([]string{"Copper", "Window", "Rain", "3"}, "-")
	resetPassword = strings.Join([]string{"Violet", "Tram", "Ladder", "7"}, "-")
	shortPassword = strings.Join([]string{"Short", "Pw", "1"}, "-")
)

func newChangePasswordHandler(t *testing.T) (*AuthHandler, *gorm.DB) {
	t.Helper()
	prevSecret, prevStore := structs.SecretKey, session.GlobalStore
	structs.SecretKey = []byte(t.Name() + strings.Repeat("k", 32))
	db := newThrottleTestDB(t)
	require.NoError(t, db.AutoMigrate(&session.UserSession{}))
	session.GlobalStore = session.NewStore(db)
	t.Cleanup(func() { structs.SecretKey, session.GlobalStore = prevSecret, prevStore })
	h := newTestAuthHandler(t, db)
	h.SetLoginThrottle(auththrottle.New(db, auththrottle.Config{MaxAttempts: 3}))
	return h, db
}

// signedInSession stores a live session and returns its id and access token.
func signedInSession(t *testing.T, userID *uint, provider, address string) (uint, string) {
	t.Helper()
	sess, err := session.GlobalStore.Create(session.CreateInput{
		UserID: userID, Address: address, Provider: provider,
		TokenHash: session.HashToken(t.Name() + provider + address + time.Now().String()),
		ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	var id uint
	if userID != nil {
		id = *userID
	}
	token, err := server.GenerateUserToken(id, "", address, "user", sess.ID)
	require.NoError(t, err)
	require.NoError(t, session.GlobalStore.UpdateTokenHash(sess.ID, session.HashToken(token)))
	return sess.ID, token
}

func changePassword(h *AuthHandler, userID any, address, token, current, next string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body, _ := json.Marshal(map[string]string{"current_password": current, "new_password": next})
	c.Request = httptest.NewRequest(http.MethodPost, "/password/change", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.AddCookie(&http.Cookie{Name: "session_token", Value: token})
	c.Set("user_id", userID)
	c.Set("address", address)
	h.ChangePassword(c)
	return w
}

func revoked(t *testing.T, db *gorm.DB, id uint) bool {
	t.Helper()
	var sess session.UserSession
	require.NoError(t, db.First(&sess, id).Error)
	return sess.Revoked
}

func TestChangePasswordKeepsThisSessionAndEndsTheOthers(t *testing.T) {
	h, db := newChangePasswordHandler(t)
	seedVerifiedUser(t, db, "owner@example.com", firstPassword)
	const wallet = "0xabc123abc123abc123abc123abc123abc123abcd"
	var user database.User
	require.NoError(t, db.First(&user).Error)
	require.NoError(t, db.Model(&user).Update("address", wallet).Error)
	require.NoError(t, db.Model(&UserAuth{}).Where("1 = 1").Updates(map[string]any{
		"reset_token": "old-reset", "reset_expiry": time.Now().Add(time.Hour),
	}).Error)

	here, token := signedInSession(t, &user.ID, "email", "")
	other, _ := signedInSession(t, &user.ID, "google", "")
	walletSession, _ := signedInSession(t, nil, "web3", wallet)
	staff, _ := signedInSession(t, &user.ID, "staff_code", "")

	w := changePassword(h, float64(user.ID), "", token, firstPassword, nextPassword)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	assert.False(t, revoked(t, db, here), "the person who changed it stays signed in")
	assert.True(t, revoked(t, db, other))
	assert.True(t, revoked(t, db, walletSession))
	assert.False(t, revoked(t, db, staff), "a staff row only shares the number")

	_, err := h.authService.LoginWithEmail("owner@example.com", firstPassword)
	require.ErrorIs(t, err, ErrInvalidCredentials)
	_, err = h.authService.LoginWithEmail("owner@example.com", nextPassword)
	require.NoError(t, err)
	var identity UserAuth
	require.NoError(t, db.First(&identity).Error)
	assert.Empty(t, identity.ResetToken)
}

func TestChangePasswordSharesTheSignInLockout(t *testing.T) {
	h, db := newChangePasswordHandler(t)
	seedVerifiedUser(t, db, "owner@example.com", firstPassword)
	userID := uint(1)
	here, token := signedInSession(t, &userID, "email", "")
	other, _ := signedInSession(t, &userID, "email", "")

	w := changePassword(h, userID, "", token, firstPassword, "short")
	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "VALIDATION_WEAK_PASSWORD")

	for range 3 {
		w = changePassword(h, userID, "", token, "wrong", nextPassword)
		// Never 401: that would sign the person out.
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "current_password_wrong")
	}
	w = changePassword(h, userID, "", token, firstPassword, nextPassword)
	require.Equal(t, http.StatusTooManyRequests, w.Code, "locked, even with the right password")
	assert.False(t, revoked(t, db, here))
	assert.False(t, revoked(t, db, other))
	_, err := h.authService.LoginWithEmail("owner@example.com", firstPassword)
	require.NoError(t, err, "nothing changed")
}

func TestChangePasswordForAccountsWithoutOne(t *testing.T) {
	h, db := newChangePasswordHandler(t)
	const wallet = "0xdddddddddddddddddddddddddddddddddddddddd"
	google := database.User{Email: "google@example.com"}
	require.NoError(t, db.Create(&google).Error)
	require.NoError(t, db.Create(&UserAuth{UserID: google.ID, Provider: "google", ProviderUserID: "g-1", EmailVerified: true}).Error)
	require.NoError(t, db.Create(&database.User{Address: wallet}).Error)

	_, token := signedInSession(t, &google.ID, "google", "")
	w := changePassword(h, google.ID, "", token, firstPassword, nextPassword)
	require.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "no_password")

	_, token = signedInSession(t, nil, "web3", wallet)
	w = changePassword(h, nil, wallet, token, firstPassword, nextPassword)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())

	w = changePassword(h, nil, "", token, firstPassword, nextPassword)
	require.Equal(t, http.StatusUnauthorized, w.Code)
}

// A reset that lands between the check and the write wins.
func TestChangePasswordLosesToAConcurrentReset(t *testing.T) {
	h, db := newChangePasswordHandler(t)
	seedVerifiedUser(t, db, "owner@example.com", firstPassword)
	identity, err := h.authService.PasswordIdentity(1)
	require.NoError(t, err)
	reset, err := HashPassword(resetPassword)
	require.NoError(t, err)
	require.NoError(t, db.Model(&UserAuth{}).Where("1 = 1").Update("password_hash", reset).Error)

	require.ErrorIs(t, h.authService.ChangePassword(identity, nextPassword), ErrInvalidCredentials)
	_, err = h.authService.LoginWithEmail("owner@example.com", resetPassword)
	require.NoError(t, err)
}

func TestAuthMethodsSayWhetherThereIsAPassword(t *testing.T) {
	h, db := newChangePasswordHandler(t)
	seedVerifiedUser(t, db, "owner@example.com", firstPassword)
	const wallet = "0xeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	require.NoError(t, db.Create(&database.User{Address: wallet}).Error)

	methods := func(userID any, address string) (int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/methods", nil)
		c.Set("user_id", userID)
		c.Set("address", address)
		h.GetAuthMethods(c)
		return w.Code, w.Body.String()
	}
	code, body := methods(float64(1), "")
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"has_password":true`)
	assert.NotContains(t, body, "$2a$")

	code, body = methods(nil, wallet)
	require.Equal(t, http.StatusOK, code, body)
	assert.NotContains(t, body, "has_password")
}
