package crm

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/auth"
	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/locales"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/session"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	customerResetTokenTTL = time.Hour

	// Per-address budget, on top of the per-IP limiter on the route, so that
	// nobody can flood a guest's inbox from many addresses.
	customerResetEmailLimit  = 3
	customerResetEmailWindow = time.Hour

	customerResetRequestedMessage = "If an account exists with this email, a reset link will be sent"
)

// PasswordResetMailer sends the reset link; *emails.EmailServer implements it.
type PasswordResetMailer interface {
	SendPasswordResetEmail(to []string, resetLink, language string) error
}

// IssuePasswordResetToken stores a new single-use reset token for an active
// customer and returns its raw value with the customer's language. Only the hash
// is stored. An unknown or inactive address gives an empty token and no error.
func (s *Service) IssuePasswordResetToken(email string) (token, language string, err error) {
	var customer database.Customer
	err = s.db.Select("id").
		Where("email = ? AND is_active = ?", normalizeCustomerEmail(email), true).
		First(&customer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("load customer for password reset: %w", err)
	}

	token, err = auth.GenerateToken(32)
	if err != nil {
		return "", "", fmt.Errorf("generate customer reset token: %w", err)
	}
	result := s.db.Model(&database.Customer{}).
		Where("id = ? AND is_active = ?", customer.ID, true).
		Updates(map[string]interface{}{
			"password_reset_token":  auth.HashToken(token),
			"password_reset_expiry": time.Now().Add(customerResetTokenTTL),
		})
	if result.Error != nil {
		return "", "", fmt.Errorf("store customer reset token: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return "", "", nil
	}

	var prefs database.CustomerPreferences
	if err := s.db.Select("preferred_language").
		Where("customer_id = ?", customer.ID).
		Take(&prefs).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("[CRM] could not load the language of customer %d for a reset email: %v", customer.ID, err)
	}
	return token, prefs.PreferredLanguage, nil
}

// ResetPassword sets a new password with a token from IssuePasswordResetToken
// and returns the customer id. The final update matches the token again, so of
// two concurrent requests with one link only the first succeeds.
func (s *Service) ResetPassword(token, newPassword string) (uint, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, ErrCustomerResetTokenInvalid
	}
	if len(newPassword) > auth.PasswordMaxBytes {
		return 0, ErrCustomerPasswordTooLong
	}
	tokenHash := auth.HashToken(token)

	var customer database.Customer
	err := s.db.Select("id").
		Where("password_reset_token = ? AND password_reset_expiry > ? AND is_active = ?", tokenHash, time.Now(), true).
		First(&customer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, ErrCustomerResetTokenInvalid
	}
	if err != nil {
		return 0, fmt.Errorf("load customer reset token: %w", err)
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return 0, fmt.Errorf("failed to hash password: %w", err)
	}

	result := s.db.Model(&database.Customer{}).
		Where("id = ? AND password_reset_token = ? AND password_reset_expiry > ? AND is_active = ?",
			customer.ID, tokenHash, time.Now(), true).
		Updates(map[string]interface{}{
			"password_hash":         string(hashedPassword),
			"password_reset_token":  "",
			"password_reset_expiry": nil,
			// The link was delivered to this mailbox.
			"email_verified": true,
		})
	if result.Error != nil {
		return 0, fmt.Errorf("store customer password: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return 0, ErrCustomerResetTokenInvalid
	}
	return customer.ID, nil
}

// SetPasswordResetMailer enables the reset emails and their per-address limit.
func (h *Handler) SetPasswordResetMailer(mailer PasswordResetMailer) {
	h.resetMailer = mailer
	h.resetLimiter = auth.NewRateLimiter(customerResetEmailWindow, customerResetEmailLimit)
}

// CustomerPasswordResetRequest asks for a reset link. Language is the language
// the guest is reading the page in.
type CustomerPasswordResetRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Language string `json:"language"`
}

// CustomerPasswordResetConfirm sets a new password with a reset token.
type CustomerPasswordResetConfirm struct {
	Token       string `json:"token" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

// RequestPasswordReset emails a reset link to a customer. The answer is the same
// for every address, and the lookup and the email run after it, so neither the
// response nor its timing tells whether an account exists.
func (h *Handler) RequestPasswordReset(c *gin.Context) {
	var req CustomerPasswordResetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		server.RespondBindError(c, err)
		return
	}
	email := normalizeCustomerEmail(req.Email)

	if h.resetMailer == nil {
		log.Printf("[CRM] customer password reset requested, but no mailer is configured")
	} else if h.resetLimiter.Allow(email) {
		h.background("customer-password-reset", func() {
			h.sendPasswordReset(email, req.Language)
		})
	}
	c.JSON(http.StatusOK, gin.H{"message": customerResetRequestedMessage})
}

func (h *Handler) sendPasswordReset(email, requestLanguage string) {
	token, language, err := h.service.IssuePasswordResetToken(email)
	if err != nil {
		log.Printf("[CRM] customer password reset request failed: %v", err)
		return
	}
	if token == "" {
		return
	}
	if locales.IsGuestLocale(requestLanguage) {
		language = requestLanguage
	}
	link := config.FrontendBaseURL() + "/guest/reset-password?token=" + url.QueryEscape(token)
	if err := h.resetMailer.SendPasswordResetEmail([]string{email}, link, locales.EmailFamily(language)); err != nil {
		log.Printf("[CRM] could not send a customer password reset email: %v", err)
	}
}

// ResetPassword sets a new customer password and signs every guest session of
// that customer out.
func (h *Handler) ResetPassword(c *gin.Context) {
	var req CustomerPasswordResetConfirm
	if err := c.ShouldBindJSON(&req); err != nil {
		server.RespondBindError(c, err)
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, err.Error())
		return
	}

	customerID, err := h.service.ResetPassword(req.Token, req.NewPassword)
	if err != nil {
		if errors.Is(err, ErrCustomerResetTokenInvalid) {
			server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "Invalid or expired reset token")
			return
		}
		log.Printf("[CRM] customer password reset failed: %v", err)
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to reset password")
		return
	}

	if session.GlobalStore != nil {
		if err := session.GlobalStore.RevokeAllForScopedUserWithReason(
			customerID, session.RevocationReasonSecurityReset, "customer",
		); err != nil {
			log.Printf("[CRM] could not revoke the sessions of customer %d after a password reset: %v", customerID, err)
			server.RespondWithError(c, http.StatusInternalServerError, "sign_out_partial",
				"Password was reset, but other sessions could not be signed out. Sign in and sign out of every device, or contact support.")
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"message": "Password reset successfully"})
}
