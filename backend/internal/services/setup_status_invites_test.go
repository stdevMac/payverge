package services

import (
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/require"
	gormlogger "gorm.io/gorm/logger"
)

func TestSetupStatusRequiredCountsIgnoreOptionalSteps(t *testing.T) {
	tests := []struct {
		name          string
		in            SetupStatusInput
		wantCompleted int
		wantTotal     int
		wantMissing   []string
	}{
		{"new venue", SetupStatusInput{BusinessName: "B", DefaultCurrency: "USD"}, 1, 3, []string{"menu", "tables"}},
		{"nothing at all", SetupStatusInput{}, 0, 3, []string{"menu", "tables", "profile"}},
		{"staff and payments do not count", SetupStatusInput{
			BusinessName: "B", DefaultCurrency: "USD", StaffCount: 2, ActivePluginCount: 1,
		}, 1, 3, []string{"menu", "tables"}},
		{"ready", firstValueSetupInput(), 3, 3, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := ComputeSetupStatusFromInput(tt.in)
			require.Equal(t, tt.wantCompleted, status.RequiredCompleted)
			require.Equal(t, tt.wantTotal, status.RequiredTotal)
			require.Equal(t, tt.wantMissing, status.MissingRequiredSteps())
			require.Equal(t, len(tt.wantMissing) == 0, status.RequiredDone)
			require.Equal(t, 5, status.TotalCount, "the total used by emails must not change")
		})
	}
}

// The Team tab already treats an invitation as a started team; so must setup.
func TestSetupStatusPendingInvitationStartsTheTeam(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	require.NoError(t, db.AutoMigrate(&database.StaffInvitation{}))
	business := &database.Business{BusinessId: "invites", Name: "Invites", OwnerAddress: "0xOwner", IsActive: true}
	require.NoError(t, db.Create(business).Error)

	invite := func(token string, businessID uint, status database.InvitationStatus, expiresIn time.Duration) {
		require.NoError(t, db.Create(&database.StaffInvitation{
			BusinessID: businessID, Email: token + "@example.com", Name: token, Role: "server",
			Token: token, Status: status, InvitedBy: "0xOwner", ExpiresAt: time.Now().Add(expiresIn),
		}).Error)
	}
	invite("expired", business.ID, database.InvitationStatusPending, -time.Hour)
	invite("revoked", business.ID, database.InvitationStatusRevoked, time.Hour)
	invite("elsewhere", business.ID+1, database.InvitationStatusPending, time.Hour)

	status, err := ComputeSetupStatus(business.ID)
	require.NoError(t, err)
	require.False(t, status.StaffDone)

	invite("open", business.ID, database.InvitationStatusPending, time.Hour)
	status, err = ComputeSetupStatus(business.ID)
	require.NoError(t, err)
	require.True(t, status.StaffDone)
	require.Zero(t, status.Input.StaffCount, "nobody has joined yet")
	require.EqualValues(t, 1, status.Input.PendingInvites)
}

func TestLoadSetupSignalsInvitationLookupIsFailQuiet(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	require.NoError(t, db.Migrator().DropTable(&database.StaffInvitation{}))

	signals, err := LoadSetupSignals(db, 1)
	require.NoError(t, err)
	require.Nil(t, signals.PendingInvites, "a failed lookup is unknown, not zero")
}

// Perf gate: the Overview polls this, so it must stay five narrow reads.
func TestLoadSetupSignalsQueryShape(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	require.NoError(t, db.AutoMigrate(&database.StaffInvitation{}))

	rec := &checkerSQLRecorder{Interface: gormlogger.Discard}
	orig := db.Logger
	db.Logger = rec
	t.Cleanup(func() { db.Logger = orig })

	_, err := LoadSetupSignals(db, 1)
	require.NoError(t, err)
	require.Len(t, rec.statements, 5, "statements: %v", rec.statements)
	for _, statement := range rec.statements {
		require.NotContains(t, strings.ToUpper(statement), "SELECT *")
	}
}
