package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
	"github.com/stdevmac/payverge/backend/internal/structs"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var errLaunchIdentityAlreadyExists = errors.New("launch identity already exists")

var (
	// The admission service's own errors, under the names this package uses.
	ErrLaunchInviteRequired       = runtimecontrol.ErrInviteRequired
	ErrLaunchInviteExpired        = runtimecontrol.ErrInviteExpired
	ErrLaunchCohortFull           = runtimecontrol.ErrCohortFull
	ErrLaunchInviteAlreadyClaimed = runtimecontrol.ErrInviteAlreadyClaimed
	// ErrRegistrationClosed: REGISTRATION_MODE=closed refuses every new
	// identity; existing identities still sign in.
	ErrRegistrationClosed     = runtimecontrol.ErrRegistrationClosed
	ErrArchivedWalletIdentity = errors.New("this account is scheduled for deletion")
)

type launchIdentityAdmissionFunc func(context.Context, string, string, func(*gorm.DB) error) error

var launchIdentityAdmission launchIdentityAdmissionFunc = func(context.Context, string, string, func(*gorm.DB) error) error {
	return ErrLaunchInviteRequired
}

// SetLaunchIdentityAdmission wires the durable runtime-control admission service.
// Nil restores the fail-closed default.
func SetLaunchIdentityAdmission(admit launchIdentityAdmissionFunc) {
	if admit == nil {
		launchIdentityAdmission = func(context.Context, string, string, func(*gorm.DB) error) error {
			return ErrLaunchInviteRequired
		}
		return
	}
	launchIdentityAdmission = admit
}

func walletInviteIdentity(address string) string {
	return "wallet:" + strings.ToLower(strings.TrimSpace(address))
}

func databaseUserToStruct(user database.User) structs.User {
	return structs.User{
		Address:                 user.Address,
		Email:                   user.Email,
		Name:                    user.Name,
		AuthMethod:              user.AuthMethod,
		Role:                    structs.Role(user.Role),
		NotificationPreferences: user.NotificationPreferences,
		LanguageSelected:        user.LanguageSelected,
	}
}

// getOrCreateWalletUserWithInvite preserves sign-in for an existing SIWE
// identity but makes first-time identity creation consume one durable cohort
// invitation atomically with the user row.
func getOrCreateWalletUserWithInvite(ctx context.Context, address string, role structs.Role, inviteCode string) (structs.User, bool, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	var existingRecord database.User
	lookupErr := database.GetDB().Where("address = ?", address).First(&existingRecord).Error
	if lookupErr == nil {
		if existingRecord.DeletedAt != nil {
			return structs.User{}, false, ErrArchivedWalletIdentity
		}
		return databaseUserToStruct(existingRecord), false, nil
	}
	if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return structs.User{}, false, lookupErr
	}

	var created database.User
	err := launchIdentityAdmission(
		ctx,
		walletInviteIdentity(address),
		inviteCode,
		func(tx *gorm.DB) error {
			var existing database.User
			err := tx.Where("address = ?", address).First(&existing).Error
			if err == nil {
				return errLaunchIdentityAlreadyExists
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			created = database.User{Address: address, Role: string(role), NotificationPreferences: structs.NewAccountNotificationPreferences()}
			return tx.Create(&created).Error
		},
	)
	if errors.Is(err, errLaunchIdentityAlreadyExists) {
		var raced database.User
		if lookupErr := database.GetDB().Where("address = ?", address).First(&raced).Error; lookupErr != nil {
			return structs.User{}, false, lookupErr
		}
		if raced.DeletedAt != nil {
			return structs.User{}, false, ErrArchivedWalletIdentity
		}
		return databaseUserToStruct(raced), false, nil
	}
	if err != nil {
		return structs.User{}, false, err
	}
	return databaseUserToStruct(created), true, nil
}

func respondLaunchInviteAdmissionError(c *gin.Context, err error) bool {
	if errors.Is(err, ErrArchivedWalletIdentity) {
		RespondWithError(c, http.StatusForbidden, ErrCodeForbidden,
			"This account is scheduled for deletion. Contact support to restore it.")
		return true
	}
	return RespondSignUpRefused(c, err)
}

// RespondSignUpRefused answers an email or wallet sign-up that registration
// mode or its invite code did not admit, and reports whether it did.
// params.reason lets the sign-up dialog explain it on the invite field; an
// unknown code is indistinguishable from an expired one.
func RespondSignUpRefused(c *gin.Context, err error) bool {
	status, code := http.StatusForbidden, ErrCodeForbidden
	var reason, message string
	switch {
	case errors.Is(err, runtimecontrol.ErrRegistrationClosed):
		reason, message = "registration_closed", "Registration is closed on this instance"
	case errors.Is(err, runtimecontrol.ErrInviteRequired):
		reason, message = "invite_required", "A valid launch invitation is required"
	case errors.Is(err, runtimecontrol.ErrInviteExpired):
		reason, message = "invite_expired", "A valid launch invitation is required"
	case errors.Is(err, runtimecontrol.ErrCohortFull):
		status, code = http.StatusConflict, ErrCodeConflict
		reason, message = "invite_full", "This launch cohort is full"
	case errors.Is(err, runtimecontrol.ErrInviteAlreadyClaimed):
		status, code = http.StatusConflict, ErrCodeConflict
		reason, message = "invite_already_claimed", "This identity has already claimed an invitation"
	default:
		return false
	}
	RespondWithErrorParams(c, status, code, message, map[string]interface{}{"reason": reason})
	return true
}
