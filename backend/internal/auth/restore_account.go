package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"gorm.io/gorm"
)

var (
	// ErrRestoreNotFound: no deleted account still holds this email or wallet.
	// An account past its grace period has been anonymized and never matches.
	ErrRestoreNotFound = errors.New("no deleted account to restore")
	// ErrRestoreAmbiguous: more than one deleted account matches.
	ErrRestoreAmbiguous = errors.New("more than one deleted account matches")
	// ErrRestoreIdentityInUse: a live account now uses the email or wallet.
	ErrRestoreIdentityInUse = errors.New("another active account uses this email or wallet")
)

// RestoreDeletedAccount cancels a self-service account deletion that has not
// been carried out yet. Exactly one of email and address identifies the
// account; userID (0: any) picks one when several match. Sign-in methods are
// left as they are and old sessions stay revoked. It returns the user id and
// whether the account still has a sign-in method.
func RestoreDeletedAccount(ctx context.Context, db *gorm.DB, email, address string, userID uint) (uint, bool, error) {
	var restored uint
	var canSignIn bool
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockBootstrapAdmin(tx); err != nil {
			return err
		}
		match := tx.Select("id", "email", "address").Where("deleted_at IS NOT NULL")
		if email != "" {
			match = match.Where("LOWER(TRIM(email)) = ?", NormalizeEmail(email))
		} else {
			match = match.Where("LOWER(address) = ?", strings.ToLower(strings.TrimSpace(address)))
		}
		if userID != 0 {
			match = match.Where("id = ?", userID)
		}
		var found []database.User
		if err := match.Order("id").Limit(20).Find(&found).Error; err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrRestoreNotFound
		}
		if len(found) > 1 {
			ids := make([]string, len(found))
			for i, u := range found {
				ids[i] = fmt.Sprint(u.ID)
			}
			return fmt.Errorf("%w: user ids %s", ErrRestoreAmbiguous, strings.Join(ids, ", "))
		}
		user := found[0]

		// Both identities must be free, whichever one was used to find it.
		identities := []struct{ column, value string }{
			{"LOWER(TRIM(email))", NormalizeEmail(user.Email)},
			{"LOWER(address)", strings.ToLower(strings.TrimSpace(user.Address))},
		}
		for _, identity := range identities {
			if identity.value == "" {
				continue
			}
			var live int64
			if err := tx.Model(&database.User{}).
				Where("deleted_at IS NULL AND id <> ?", user.ID).
				Where(identity.column+" = ?", identity.value).
				Count(&live).Error; err != nil {
				return err
			}
			if live > 0 {
				return ErrRestoreIdentityInUse
			}
		}

		// The identity guard loses against an erasure that committed first.
		res := tx.Model(&database.User{}).
			Where("id = ? AND deleted_at IS NOT NULL AND (COALESCE(email, '') <> '' OR COALESCE(address, '') <> '')", user.ID).
			Updates(map[string]any{
				"deleted_at":            nil,
				"deletion_scheduled_at": nil,
				"deletion_reason":       "",
				"updated_at":            time.Now().UTC(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrRestoreNotFound
		}
		var logins int64
		if err := tx.Model(&UserAuth{}).Where("user_id = ?", user.ID).Count(&logins).Error; err != nil {
			return err
		}
		restored, canSignIn = user.ID, logins > 0 || strings.TrimSpace(user.Address) != ""
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return restored, canSignIn, nil
}
