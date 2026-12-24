package auth

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/verification"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Verification links are single-use credentials. Opening one again reports that
// the address is verified, and cannot mint another session.
func TestVerifyEmailServiceReportsConsumedToken(t *testing.T) {
	h, db := newAuthEnvelopeHandler(t)
	svc := h.authService
	user := database.User{Email: "idem@example.com", Name: "Idem", Role: "user", AuthMethod: "email"}
	require.NoError(t, db.Create(&user).Error)

	authRecord, plaintext, err := svc.RegisterWithEmail(user.Email, "password123", user.Name)
	require.NoError(t, err)
	authRecord.UserID = user.ID
	require.NoError(t, svc.CreateAuth(authRecord))

	// First use verifies.
	require.NoError(t, verifyEmailToken(svc, plaintext))

	assert.ErrorIs(t, verifyEmailToken(svc, plaintext), verification.ErrAlreadyVerified)

	// The address changed since: the old inbox learns nothing about the account.
	require.NoError(t, db.Model(&user).Update("email", "moved@example.com").Error)
	assert.ErrorIs(t, verifyEmailToken(svc, plaintext), ErrTokenInvalid)
	require.NoError(t, db.Model(&user).Update("email", "idem@example.com").Error)

	// Past its expiry a used link is an expired link.
	require.NoError(t, db.Model(&UserAuth{}).Where("user_id = ?", user.ID).
		Update("verification_expiry", time.Now().Add(-time.Minute)).Error)
	assert.ErrorIs(t, verifyEmailToken(svc, plaintext), ErrTokenExpired)
}

func TestVerifyEmailHandlerReportsConsumedTokenWithoutSession(t *testing.T) {
	h, db := newAuthEnvelopeHandler(t)
	user := database.User{Email: "twice@example.com", Name: "Tw", Role: "user", AuthMethod: "email"}
	require.NoError(t, db.Create(&user).Error)

	authRecord, plaintext, err := h.authService.RegisterWithEmail(user.Email, "password123", user.Name)
	require.NoError(t, err)
	authRecord.UserID = user.ID
	require.NoError(t, h.authService.CreateAuth(authRecord))

	w1, c1 := postJSON(t, map[string]string{"token": plaintext})
	h.VerifyEmail(c1)
	require.Equal(t, http.StatusOK, w1.Code)

	w2, c2 := postJSON(t, map[string]string{"token": plaintext})
	h.VerifyEmail(c2)
	require.Equal(t, http.StatusOK, w2.Code)
	assert.JSONEq(t, `{"success":true,"already_verified":true,"message":"Email already verified"}`, w2.Body.String())
	assert.Empty(t, w2.Header().Values("Set-Cookie"), "a used link must not sign anyone in")
}

// Anti-enumeration lock: an UNKNOWN token's response must be byte-for-byte the
// same generic envelope as before this change (see also
// TestVerifyEmailInvalidTokenReturnsCodedEnvelope).
func TestVerifyEmailUnknownTokenStaysGeneric(t *testing.T) {
	h, _ := newAuthEnvelopeHandler(t)
	w, c := postJSON(t, map[string]string{"token": "never-issued"})
	h.VerifyEmail(c)
	require.Equal(t, http.StatusBadRequest, w.Code)
	var body map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "VALIDATION_INVALID_INPUT", body["code"])
	assert.NotContains(t, body, "already_verified")
}
