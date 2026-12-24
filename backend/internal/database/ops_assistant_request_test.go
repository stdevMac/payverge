package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupOpsRequestDB(t *testing.T) {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := gdb.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, gdb.AutoMigrate(&OpsAssistantRequest{}))
	SetTestDB(gdb)
}

func TestClaimOpsAssistantRequest_ReplayCompleted(t *testing.T) {
	setupOpsRequestDB(t)
	row, replay, err := ClaimOpsAssistantRequest(7, "req-1")
	require.NoError(t, err)
	require.False(t, replay)
	require.NotNil(t, row)

	require.NoError(t, CompleteOpsAssistantRequest(row.ID, 1, 2, 3, ""))

	again, replay, err := ClaimOpsAssistantRequest(7, "req-1")
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, row.ID, again.ID)
	require.Equal(t, "completed", again.Status)
}

func TestClaimOpsAssistantRequest_InFlightConflict(t *testing.T) {
	setupOpsRequestDB(t)
	_, _, err := ClaimOpsAssistantRequest(7, "req-2")
	require.NoError(t, err)
	_, _, err = ClaimOpsAssistantRequest(7, "req-2")
	require.ErrorIs(t, err, ErrOpsAssistantRequestInFlight)
}

func TestClaimOpsAssistantRequest_FailedRequestCanBeRetriedOnce(t *testing.T) {
	setupOpsRequestDB(t)
	first, _, err := ClaimOpsAssistantRequest(7, "req-3")
	require.NoError(t, err)
	require.NoError(t, FailOpsAssistantRequest(first, 11, 12, "error"))

	again, replay, err := ClaimOpsAssistantRequest(7, "req-3")
	require.NoError(t, err)
	require.False(t, replay)
	require.Equal(t, first.ID, again.ID)
	require.Equal(t, uint(11), *again.ThreadID)
	require.Equal(t, uint(12), *again.UserMessageID)
	require.NotEqual(t, first.ClaimToken, again.ClaimToken)

	// The retry holds the claim: a second one waits, and the first worker can
	// no longer release it.
	_, _, err = ClaimOpsAssistantRequest(7, "req-3")
	require.ErrorIs(t, err, ErrOpsAssistantRequestInFlight)
	require.NoError(t, FailOpsAssistantRequest(first, 0, 0, "error"))
	_, _, err = ClaimOpsAssistantRequest(7, "req-3")
	require.ErrorIs(t, err, ErrOpsAssistantRequestInFlight)
}

func TestClaimOpsAssistantRequest_AbandonedClaimIsTakenOver(t *testing.T) {
	setupOpsRequestDB(t)
	first, _, err := ClaimOpsAssistantRequest(7, "req-4")
	require.NoError(t, err)
	require.NoError(t, GetDB().Model(&OpsAssistantRequest{}).Where("id = ?", first.ID).
		Update("claimed_at", time.Now().UTC().Add(-2*opsAssistantClaimStaleAfter)).Error)

	again, replay, err := ClaimOpsAssistantRequest(7, "req-4")
	require.NoError(t, err)
	require.False(t, replay)
	require.Equal(t, first.ID, again.ID)
}
