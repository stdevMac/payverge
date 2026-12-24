package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Deleting the only platform admin would leave the server without anyone who
// can open /admin. Someone who already left does not count as another admin.
func TestDeleteAccount_RefusesTheLastPlatformAdmin(t *testing.T) {
	db, owner := setupAccountDeletionTest(t)
	admin := &database.User{Email: "admin@example.com", Role: "admin"}
	require.NoError(t, db.Create(admin).Error)
	gone := time.Now().Add(-time.Hour)
	require.NoError(t, db.Create(&database.User{Email: "gone@example.com", Role: "admin", DeletedAt: &gone}).Error)

	w := callAccountDeletion(t, admin.ID, admin.Email)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), ErrCodeLastPlatformAdmin)
	var after database.User
	require.NoError(t, db.First(&after, admin.ID).Error)
	require.Nil(t, after.DeletedAt)

	// Everyone else is unaffected.
	require.Equal(t, http.StatusOK, callAccountDeletion(t, owner.ID, owner.Email).Code)

	second := &database.User{Email: "second@example.com", Role: "admin"}
	require.NoError(t, db.Create(second).Error)
	require.Equal(t, http.StatusOK, callAccountDeletion(t, admin.ID, admin.Email).Code)
	require.Equal(t, http.StatusConflict, callAccountDeletion(t, second.ID, second.Email).Code)
}
