package crm

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/auth"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/session"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type sentReset struct{ to, link, language string }

type fakeResetMailer struct {
	sent []sentReset
	err  error
}

func (m *fakeResetMailer) SendPasswordResetEmail(to []string, link, language string) error {
	m.sent = append(m.sent, sentReset{strings.Join(to, ","), link, language})
	return m.err
}

func (m *fakeResetMailer) lastToken(t *testing.T) string {
	t.Helper()
	require.NotEmpty(t, m.sent)
	link, err := url.Parse(m.sent[len(m.sent)-1].link)
	require.NoError(t, err)
	token := link.Query().Get("token")
	require.NotEmpty(t, token)
	return token
}

func setupPasswordReset(t *testing.T) (*gorm.DB, *Handler, *fakeResetMailer) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("PUBLIC_URL", "https://venue.example")
	db := setupCRMHandlerTestDB(t)
	originalStore := session.GlobalStore
	session.GlobalStore = session.NewStore(db)
	t.Cleanup(func() { session.GlobalStore = originalStore })

	mailer := &fakeResetMailer{}
	handler := NewHandler(NewService(db))
	handler.SetPasswordResetMailer(mailer)
	handler.background = func(_ string, fn func()) { fn() }
	return db, handler, mailer
}

func postJSON(t *testing.T, handle gin.HandlerFunc, body map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	handle(c)
	return w
}

func reloadCustomer(t *testing.T, db *gorm.DB, id uint) database.Customer {
	t.Helper()
	var customer database.Customer
	require.NoError(t, db.First(&customer, id).Error)
	return customer
}

func TestCustomerPasswordResetRequestAnswersTheSameForEveryAddress(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	createCRMTestCustomer(t, db, "guest@example.com")
	inactive := createCRMTestCustomer(t, db, "gone@example.com")
	require.NoError(t, db.Model(inactive).Update("is_active", false).Error)

	unknown := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "nobody@example.com"})
	require.Equal(t, http.StatusOK, unknown.Code)
	off := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "gone@example.com"})
	assert.Empty(t, mailer.sent, "no email for an unknown or inactive account")

	known := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "Guest@Example.com"})
	require.Len(t, mailer.sent, 1)
	assert.Equal(t, "guest@example.com", mailer.sent[0].to)

	mailer.err = errors.New("smtp down")
	failed := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})

	for name, w := range map[string]*httptest.ResponseRecorder{"inactive": off, "known": known, "send failure": failed} {
		assert.Equal(t, unknown.Code, w.Code, name)
		assert.Equal(t, unknown.Body.String(), w.Body.String(), name)
	}
}

func TestCustomerPasswordResetRequestDoesNotWaitForTheLookup(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	createCRMTestCustomer(t, db, "guest@example.com")
	var queued []func()
	handler.background = func(_ string, fn func()) { queued = append(queued, fn) }

	w := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})

	require.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, mailer.sent)
	require.Len(t, queued, 1)
	queued[0]()
	assert.Len(t, mailer.sent, 1)
}

func TestCustomerPasswordResetRequestIsLimitedPerAddress(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	createCRMTestCustomer(t, db, "guest@example.com")
	createCRMTestCustomer(t, db, "other@example.com")

	first := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	for i := 0; i < 5; i++ {
		w := postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
		assert.Equal(t, first.Code, w.Code)
		assert.Equal(t, first.Body.String(), w.Body.String())
	}
	assert.Len(t, mailer.sent, customerResetEmailLimit)

	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "other@example.com"})
	assert.Len(t, mailer.sent, customerResetEmailLimit+1, "another address has its own budget")
}

func TestCustomerPasswordResetEmailUsesTheGuestLanguage(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	customer, err := handler.service.RegisterCustomer("guest@example.com", "password123", "Guest")
	require.NoError(t, err)
	require.NoError(t, db.Model(&database.CustomerPreferences{}).
		Where("customer_id = ?", customer.ID).Update("preferred_language", "es").Error)

	for _, language := range []string{"en", "", "not-a-locale"} {
		postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com", "language": language})
	}

	require.Len(t, mailer.sent, 3)
	assert.Equal(t, "eng", mailer.sent[0].language, "the page language wins")
	assert.Equal(t, "es", mailer.sent[1].language, "else the saved preference")
	assert.Equal(t, "es", mailer.sent[2].language, "an unknown language is ignored")
}

func TestCustomerPasswordResetTokenIsHashedAndSingleUse(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	customer, err := handler.service.RegisterCustomer("guest@example.com", "old-password", "Guest")
	require.NoError(t, err)
	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	token := mailer.lastToken(t)
	assert.True(t, strings.HasPrefix(mailer.sent[0].link, "https://venue.example/guest/reset-password?token="))

	stored := reloadCustomer(t, db, customer.ID)
	assert.Equal(t, auth.HashToken(token), stored.PasswordResetToken)
	require.NotNil(t, stored.PasswordResetExpiry)
	assert.WithinDuration(t, time.Now().Add(time.Hour), *stored.PasswordResetExpiry, time.Minute)

	// The stored hash itself is not a usable token.
	leaked := postJSON(t, handler.ResetPassword, map[string]string{"token": stored.PasswordResetToken, "new_password": "new-password"})
	assert.Equal(t, http.StatusBadRequest, leaked.Code)

	w := postJSON(t, handler.ResetPassword, map[string]string{"token": token, "new_password": "new-password"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	_, err = handler.service.AuthenticateCustomer("guest@example.com", "old-password")
	assert.ErrorIs(t, err, ErrInvalidCustomerCredentials)
	_, err = handler.service.AuthenticateCustomer("guest@example.com", "new-password")
	assert.NoError(t, err)
	stored = reloadCustomer(t, db, customer.ID)
	assert.Empty(t, stored.PasswordResetToken)
	assert.Nil(t, stored.PasswordResetExpiry)
	assert.True(t, stored.EmailVerified)

	again := postJSON(t, handler.ResetPassword, map[string]string{"token": token, "new_password": "third-password"})
	assert.Equal(t, http.StatusBadRequest, again.Code)
	assert.Contains(t, again.Body.String(), "Invalid or expired reset token")
}

func TestCustomerPasswordResetRejectsUnusableTokens(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	customer := createCRMTestCustomer(t, db, "guest@example.com")
	// A row that never asked for a reset has an empty token.
	require.NoError(t, db.Model(customer).Update("password_reset_expiry", time.Now().Add(time.Hour)).Error)
	_, err := handler.service.ResetPassword("  ", "new-password")
	assert.ErrorIs(t, err, ErrCustomerResetTokenInvalid)

	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	older := mailer.lastToken(t)
	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	latest := mailer.lastToken(t)
	_, err = handler.service.ResetPassword(older, "new-password")
	assert.ErrorIs(t, err, ErrCustomerResetTokenInvalid, "a new link replaces the previous one")

	require.NoError(t, db.Model(customer).Update("password_reset_expiry", time.Now().Add(-time.Minute)).Error)
	_, err = handler.service.ResetPassword(latest, "new-password")
	assert.ErrorIs(t, err, ErrCustomerResetTokenInvalid, "expired")

	require.NoError(t, db.Model(customer).Updates(map[string]interface{}{
		"password_reset_expiry": time.Now().Add(time.Hour), "is_active": false,
	}).Error)
	_, err = handler.service.ResetPassword(latest, "new-password")
	assert.ErrorIs(t, err, ErrCustomerResetTokenInvalid, "inactive account")
	assert.Equal(t, "hash", reloadCustomer(t, db, customer.ID).PasswordHash)
}

// Venues create customer rows without a password (staff check-in, reservations).
// Registering such an address is refused, so the reset link is how that guest
// gets a first password.
func TestCustomerPasswordResetSetsTheFirstPassword(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	customer := createCRMTestCustomer(t, db, "guest@example.com")
	require.NoError(t, db.Model(customer).Update("password_hash", "").Error)

	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	w := postJSON(t, handler.ResetPassword, map[string]string{"token": mailer.lastToken(t), "new_password": "first-password"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	_, err := handler.service.AuthenticateCustomer("guest@example.com", "first-password")
	assert.NoError(t, err)
}

func TestCustomerPasswordResetRevokesOnlyThatCustomersSessions(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	customer := createCRMTestCustomer(t, db, "guest@example.com")
	other := createCRMTestCustomer(t, db, "other@example.com")
	open := func(userID uint, provider string) uint {
		sess, err := session.GlobalStore.Create(session.CreateInput{
			UserID: &userID, Provider: provider, ExpiresAt: time.Now().Add(time.Hour),
		})
		require.NoError(t, err)
		return sess.ID
	}
	mine := []uint{open(customer.ID, "customer"), open(customer.ID, "customer")}
	// Operator ids come from another table, so the same number is another person.
	operator := open(customer.ID, "email")
	theirs := open(other.ID, "customer")

	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	w := postJSON(t, handler.ResetPassword, map[string]string{"token": mailer.lastToken(t), "new_password": "new-password"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	revoked := func(id uint) bool {
		var sess session.UserSession
		require.NoError(t, db.First(&sess, id).Error)
		return sess.Revoked
	}
	assert.True(t, revoked(mine[0]))
	assert.True(t, revoked(mine[1]))
	assert.False(t, revoked(operator))
	assert.False(t, revoked(theirs))
}

func TestCustomerPasswordResetReportsAFailedSignOut(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	createCRMTestCustomer(t, db, "guest@example.com")
	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	require.NoError(t, db.Migrator().DropTable(&session.UserSession{}))

	w := postJSON(t, handler.ResetPassword, map[string]string{"token": mailer.lastToken(t), "new_password": "new-password"})

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "sign_out_partial")
}

// bcrypt refuses more than 72 bytes. That is a password the guest can shorten,
// not a server error.
func TestCustomerPasswordLengthBounds(t *testing.T) {
	db, handler, mailer := setupPasswordReset(t)
	tooLong := map[string]string{"73 bytes": strings.Repeat("a", 73), "multibyte": strings.Repeat("ñ", 37)}
	for name, password := range tooLong {
		w := postJSON(t, handler.RegisterCustomer, map[string]string{"email": "long@example.com", "password": password, "name": "Guest"})
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Contains(t, w.Body.String(), "at most 72 bytes", name)
	}
	longest := strings.Repeat("a", 72)
	w := postJSON(t, handler.RegisterCustomer, map[string]string{"email": "guest@example.com", "password": longest, "name": "Guest"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	postJSON(t, handler.RequestPasswordReset, map[string]string{"email": "guest@example.com"})
	token := mailer.lastToken(t)
	for name, password := range tooLong {
		w := postJSON(t, handler.ResetPassword, map[string]string{"token": token, "new_password": password})
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Contains(t, w.Body.String(), "at most 72 bytes", name)
	}
	short := postJSON(t, handler.ResetPassword, map[string]string{"token": token, "new_password": "short"})
	assert.Equal(t, http.StatusBadRequest, short.Code)

	w = postJSON(t, handler.ResetPassword, map[string]string{"token": token, "new_password": strings.Repeat("b", 72)})
	assert.Equal(t, http.StatusOK, w.Code, "a refused password does not use up the link")
	var customer database.Customer
	require.NoError(t, db.Where("email = ?", "guest@example.com").First(&customer).Error)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(customer.PasswordHash), []byte(strings.Repeat("b", 72))))
}
