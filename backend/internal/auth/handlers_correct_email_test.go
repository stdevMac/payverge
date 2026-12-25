package auth

import (
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var verifyTokenPattern = regexp.MustCompile(`/verify-email\?token=([0-9a-f]+)`)

func (p *subjectCapturingProvider) all() []emails.EmailMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]emails.EmailMessage(nil), p.messages...)
}

// linkTokenTo waits for the mail number n (1-based) and returns its link token.
func linkTokenTo(t *testing.T, p *subjectCapturingProvider, n int, to string) string {
	t.Helper()
	require.Eventually(t, func() bool { return len(p.all()) >= n }, 5*time.Second, 5*time.Millisecond)
	msg := p.all()[n-1]
	require.Equal(t, []string{to}, msg.To)
	match := verifyTokenPattern.FindStringSubmatch(html.UnescapeString(msg.HTMLBody))
	require.Len(t, match, 2, msg.HTMLBody)
	return match[1]
}

func newCorrectEmailHandler(t *testing.T) (*AuthHandler, *gorm.DB, *subjectCapturingProvider) {
	t.Helper()
	setEmailMode(t, "smtp", "required")
	h, db, provider := newRegisterLanguageHandler(t)
	require.NoError(t, db.Exec(runtimeControlTestSchema).Error)
	h.SetRegistrationAdmission(runtimecontrol.New(db).WithRegistrationMode(
		func() config.RegistrationModeValue { return config.RegistrationModeInvite }))
	return h, db, provider
}

func mintSingleInvite(t *testing.T, h *AuthHandler) string {
	t.Helper()
	_, code, err := h.registrationAdmission.CreateInviteBatch(t.Context(), runtimecontrol.CreateInviteBatchInput{
		Name: "one", CohortCap: 1, Owner: "self-host", Reason: "test", ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
	})
	require.NoError(t, err)
	return code
}

func registerInvited(t *testing.T, h *AuthHandler, email string) {
	t.Helper()
	w, c := postJSON(t, map[string]string{
		"email": email, "password": "password123", "name": "Bruno Díaz", "invite_code": mintSingleInvite(t, h),
	})
	h.Register(c)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}

func correctEmail(t *testing.T, h *AuthHandler, email, password, newEmail string) (int, string) {
	t.Helper()
	w, c := postJSON(t, map[string]string{"email": email, "password": password, "new_email": newEmail})
	h.CorrectEmail(c)
	return w.Code, w.Body.String()
}

func verifyLinkToken(t *testing.T, h *AuthHandler, token string) (int, AuthResponse) {
	t.Helper()
	w, c := postJSON(t, map[string]string{"token": token})
	h.VerifyEmail(c)
	var body AuthResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return w.Code, body
}

func TestCorrectEmailMovesTheUnverifiedAccountWithItsInvite(t *testing.T) {
	h, db, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	oldToken := linkTokenTo(t, provider, 1, "tyop@example.com")

	code, body := correctEmail(t, h, "tyop@example.com", "password123", "Right@Example.com")
	require.Equal(t, http.StatusOK, code, body)
	newToken := linkTokenTo(t, provider, 2, "right@example.com")
	assert.Contains(t, provider.all()[1].HTMLBody, "Bruno Díaz")

	// Nothing moves before the new inbox is proven, and the old link is dead.
	var user database.User
	require.NoError(t, db.First(&user).Error)
	assert.Equal(t, "tyop@example.com", user.Email)
	status, _ := verifyLinkToken(t, h, oldToken)
	assert.Equal(t, http.StatusBadRequest, status)

	require.NoError(t, db.Model(&UserAuth{}).Where("1 = 1").Updates(map[string]any{
		"reset_token": "sent-to-the-old-inbox", "reset_expiry": time.Now().Add(time.Hour)}).Error)

	status, verified := verifyLinkToken(t, h, newToken)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "right@example.com", verified.Email)
	assert.NotEmpty(t, verified.Token)

	require.NoError(t, db.First(&user, user.ID).Error)
	assert.Equal(t, "right@example.com", user.Email)
	assert.True(t, user.EmailVerified)
	var identity UserAuth
	require.NoError(t, db.First(&identity).Error)
	assert.Equal(t, "right@example.com", identity.ProviderUserID)
	assert.Empty(t, identity.ResetToken, "a reset link mailed to the old address must stop working")

	var claims []runtimecontrol.InviteClaim
	require.NoError(t, db.Find(&claims).Error)
	require.Len(t, claims, 1, "the invitation is used once")
	assert.Equal(t, "right@example.com", claims[0].NormalizedEmail)

	// The link says so when it is opened again, and mints no second session.
	status, again := verifyLinkToken(t, h, newToken)
	assert.Equal(t, http.StatusOK, status)
	assert.Empty(t, again.Token)
}

func TestCorrectEmailDoesNotTellThatAnAddressIsTaken(t *testing.T) {
	h, db, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	oldToken := linkTokenTo(t, provider, 1, "tyop@example.com")
	registerInvited(t, h, "taken@example.com")

	freeCode, freeBody := correctEmail(t, h, "tyop@example.com", "password123", "free@example.com")
	linkTokenTo(t, provider, 3, "free@example.com")
	takenCode, takenBody := correctEmail(t, h, "tyop@example.com", "password123", "taken@example.com")
	assert.Equal(t, freeCode, takenCode)
	assert.Equal(t, freeBody, takenBody)
	time.Sleep(50 * time.Millisecond)
	assert.Len(t, provider.all(), 3, "nothing is mailed to an address that has an account")

	status, _ := verifyLinkToken(t, h, oldToken)
	assert.Equal(t, http.StatusBadRequest, status, "the old link dies either way")
	var user database.User
	require.NoError(t, db.Where("email = ?", "tyop@example.com").First(&user).Error)
}

func TestCorrectEmailLinkFailsWhenTheAddressWasTakenMeanwhile(t *testing.T) {
	h, _, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	_, _ = correctEmail(t, h, "tyop@example.com", "password123", "right@example.com")
	token := linkTokenTo(t, provider, 2, "right@example.com")
	registerInvited(t, h, "right@example.com")

	status, _ := verifyLinkToken(t, h, token)
	assert.Equal(t, http.StatusBadRequest, status)
}

func TestCorrectEmailRefusals(t *testing.T) {
	h, db, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "owner@example.com")
	token := linkTokenTo(t, provider, 1, "owner@example.com")

	for _, email := range []string{"owner@example.com", "nobody@example.com"} {
		code, _ := correctEmail(t, h, email, "wrong-password", "right@example.com")
		assert.Equal(t, http.StatusUnauthorized, code, email)
	}

	require.NoError(t, db.Model(&database.User{}).Where("1 = 1").Update("role", "admin").Error)
	code, _ := correctEmail(t, h, "owner@example.com", "password123", "right@example.com")
	assert.Equal(t, http.StatusForbidden, code)
	require.NoError(t, db.Model(&database.User{}).Where("1 = 1").Update("role", "user").Error)

	status, _ := verifyLinkToken(t, h, token)
	require.Equal(t, http.StatusOK, status)
	code, _ = correctEmail(t, h, "owner@example.com", "password123", "right@example.com")
	assert.Equal(t, http.StatusConflict, code, "a verified account changes its address in Settings")
	assert.Len(t, provider.all(), 1)
}

func TestCorrectEmailIsRateLimited(t *testing.T) {
	h, _, _ := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	for i := 0; i < 5; i++ {
		code, body := correctEmail(t, h, "tyop@example.com", "password123", "right@example.com")
		require.Equal(t, http.StatusOK, code, body)
	}
	code, _ := correctEmail(t, h, "tyop@example.com", "password123", "other@example.com")
	assert.Equal(t, http.StatusTooManyRequests, code)
}

func TestEveryVerificationMailGreetsByName(t *testing.T) {
	h, _, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "bruno.account@example.com")
	_, c := postJSON(t, map[string]string{"email": "bruno.account@example.com"})
	h.ResendVerification(c)
	_, c = postJSON(t, map[string]string{"email": "bruno.account@example.com", "password": "password123"})
	h.Login(c)

	messages := provider.all()
	require.Len(t, messages, 3)
	for _, m := range messages {
		assert.Contains(t, m.HTMLBody, "Hi Bruno Díaz,")
		assert.Contains(t, m.HTMLBody, "expires in 24 hours.")
	}
}

// The mistyped address may be somebody's real inbox. Whoever sets a new password
// from there must not have the owner's corrected link confirm that password.
func TestPasswordResetFromTheOldInboxEndsAPendingCorrection(t *testing.T) {
	h, db, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	resetToken, err := h.authService.RequestPasswordReset("tyop@example.com")
	require.NoError(t, err)
	code, body := correctEmail(t, h, "tyop@example.com", "password123", "right@example.com")
	require.Equal(t, http.StatusOK, code, body)
	corrected := linkTokenTo(t, provider, 2, "right@example.com")

	_, err = h.authService.ResetPassword(resetToken, "strangers-pass1")
	require.NoError(t, err)

	status, _ := verifyLinkToken(t, h, corrected)
	assert.Equal(t, http.StatusBadRequest, status)
	var user database.User
	require.NoError(t, db.First(&user).Error)
	assert.Equal(t, "tyop@example.com", user.Email)
	assert.False(t, user.EmailVerified)
}

// An ordinary confirmation link survives a password reset.
func TestPasswordResetKeepsAnOrdinaryConfirmationLink(t *testing.T) {
	h, _, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "owner@example.com")
	token := linkTokenTo(t, provider, 1, "owner@example.com")
	resetToken, err := h.authService.RequestPasswordReset("owner@example.com")
	require.NoError(t, err)
	_, err = h.authService.ResetPassword(resetToken, "another-pass1")
	require.NoError(t, err)
	status, _ := verifyLinkToken(t, h, token)
	assert.Equal(t, http.StatusOK, status)
}

// Account pages ignore the browser's language, so a mailed link carries the
// account's: a Spanish mail must not open an English page.
func TestAccountMailLinksKeepTheAccountsLanguage(t *testing.T) {
	h, db, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	require.NoError(t, db.Model(&database.User{}).Where("1 = 1").Update("language_selected", "es-AR").Error)

	_, c := postJSON(t, map[string]string{"email": "tyop@example.com"})
	h.ResendVerification(c)
	_, c = postJSON(t, map[string]string{"email": "tyop@example.com"})
	h.RequestPasswordReset(c)
	code, body := correctEmail(t, h, "tyop@example.com", "password123", "right@example.com")
	require.Equal(t, http.StatusOK, code, body)
	linkTokenTo(t, provider, 4, "right@example.com")

	for i, path := range []string{"/verify-email", "/reset-password", "/verify-email"} {
		assert.Regexp(t, path+`\?token=[0-9a-f]+&lang=es-AR`, html.UnescapeString(provider.all()[i+1].HTMLBody))
	}

	// Nothing to add for an account without a saved language.
	assert.NotContains(t, accountMailLink("/verify-email", "abc", ""), "lang=")
}

// Anybody can ask for a resend to a known address, and the owner may simply try
// to sign in. Neither may replace the link waiting in the right inbox.
func TestResendAndSignInKeepAPendingCorrection(t *testing.T) {
	h, db, provider := newCorrectEmailHandler(t)
	registerInvited(t, h, "tyop@example.com")
	code, body := correctEmail(t, h, "tyop@example.com", "password123", "right@example.com")
	require.Equal(t, http.StatusOK, code, body)
	corrected := linkTokenTo(t, provider, 2, "right@example.com")

	w, c := postJSON(t, map[string]string{"email": "tyop@example.com"})
	h.ResendVerification(c)
	require.Equal(t, http.StatusOK, w.Code)
	w, c = postJSON(t, map[string]string{"email": "tyop@example.com", "password": "password123"})
	h.Login(c)
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.NotContains(t, w.Body.String(), "verification_url")
	assert.Len(t, provider.all(), 2, "nothing more goes to the wrong inbox")

	status, verified := verifyLinkToken(t, h, corrected)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "right@example.com", verified.Email)

	// Once the corrected link has expired, a resend works again.
	registerInvited(t, h, "second@example.com")
	_, _ = correctEmail(t, h, "second@example.com", "password123", "never-opened@example.com")
	require.NoError(t, db.Model(&UserAuth{}).Where("provider_user_id = ?", "second@example.com").
		Update("verification_expiry", time.Now().Add(-time.Minute)).Error)
	token, err := h.authService.ResendVerification("second@example.com")
	require.NoError(t, err)
	assert.NotEmpty(t, token)
}
