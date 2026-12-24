package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/auth"
	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func seedDeletedUser(t *testing.T, db *gorm.DB, email, address string) database.User {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	due := at.Add(30 * 24 * time.Hour)
	user := database.User{Email: email, Address: address, DeletedAt: &at, DeletionScheduledAt: &due, DeletionReason: "changed my mind"}
	require.NoError(t, db.Create(&user).Error)
	return user
}

func loadUser(t *testing.T, db *gorm.DB, id uint) (user database.User) {
	t.Helper()
	require.NoError(t, db.First(&user, id).Error)
	return user
}

func TestAdminRestoreAccount(t *testing.T) {
	db := newCLITestDB(t)
	user := seedDeletedUser(t, db, "owner@example.com", "")
	require.NoError(t, db.Create(&auth.UserAuth{UserID: user.ID, Provider: "email", ProviderUserID: "owner@example.com", PasswordHash: "hash"}).Error)
	wallet := seedDeletedUser(t, db, "", "0xAbC")

	h := newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitOK, h.run("admin", "restore-account", "--email", "Owner@Example.com"), h.stderr.String())
	require.Contains(t, h.stdout.String(), "Restored account")
	got := loadUser(t, db, user.ID)
	require.Nil(t, got.DeletedAt)
	require.Nil(t, got.DeletionScheduledAt)
	require.Empty(t, got.DeletionReason)
	var login auth.UserAuth
	require.NoError(t, db.First(&login, "user_id = ?", user.ID).Error)
	require.Equal(t, "hash", login.PasswordHash, "the old password keeps working")

	h = newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitOK, h.run("admin", "restore-account", "--address", "0xabc"), h.stderr.String())
	require.Nil(t, loadUser(t, db, wallet.ID).DeletedAt)
}

func TestAdminRestoreAccountRefusals(t *testing.T) {
	db := newCLITestDB(t)
	for _, args := range [][]string{{}, {"--email", "a@example.com", "--address", "0x1"}} {
		h := newCLIHarness(t, db, "", nil)
		require.Equal(t, cliExitUsage, h.run(append([]string{"admin", "restore-account"}, args...)...))
		require.Zero(t, h.opened)
	}

	h := newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitError, h.run("admin", "restore-account", "--email", "nobody@example.com"))
	require.Contains(t, h.stderr.String(), "30-day grace period")

	// The wallet now belongs to a live account.
	gone := seedDeletedUser(t, db, "gone@example.com", "0xdead")
	require.NoError(t, db.Create(&database.User{Email: "live@example.com", Address: "0xDEAD"}).Error)
	h = newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitError, h.run("admin", "restore-account", "--email", "gone@example.com"))
	require.Contains(t, h.stderr.String(), "active account now uses")
	require.NotNil(t, loadUser(t, db, gone.ID).DeletedAt)

	// Two deleted accounts share a wallet: the operator must pick one.
	first := seedDeletedUser(t, db, "one@example.com", "0xtwo")
	second := seedDeletedUser(t, db, "two@example.com", "0xtwo")
	h = newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitError, h.run("admin", "restore-account", "--address", "0xtwo"))
	require.Contains(t, h.stderr.String(), "--user-id")
	require.NotNil(t, loadUser(t, db, first.ID).DeletedAt)
	require.NotNil(t, loadUser(t, db, second.ID).DeletedAt)

	h = newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitOK, h.run("admin", "restore-account", "--address", "0xtwo", "--user-id", fmt.Sprint(second.ID)), h.stderr.String())
	require.NotContains(t, h.stdout.String(), "no sign-in method", "a wallet can sign in")
	require.NotNil(t, loadUser(t, db, first.ID).DeletedAt)
	require.Nil(t, loadUser(t, db, second.ID).DeletedAt)

	// An email account whose login was removed needs a new password.
	seedDeletedUser(t, db, "bare@example.com", "")
	h = newCLIHarness(t, db, "", nil)
	require.Equal(t, cliExitOK, h.run("admin", "restore-account", "--email", "bare@example.com"), h.stderr.String())
	require.Contains(t, h.stdout.String(), "admin reset-password")
}
