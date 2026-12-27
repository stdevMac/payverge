//go:build integration_postgres

package database

import (
	"errors"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// release103Fingerprint is fingerprint_sha256 of the 1.0.0-1.0.3 baseline.
// Those releases have no numbered migration and refuse any other schema.
const release103Fingerprint = "ebd9e06196f7b276ac872dcb678c67c14175626742557f82be44654af5708a3d"

func recordActivity(gdb *gorm.DB, businessID uint, suggestionID, status string) error {
	_, err := NewDBWithConn(gdb).RecordMarketingActivity(MarketingActivity{
		BusinessID: businessID, SuggestionID: suggestionID, Play: "offer", Status: status,
		Caption:          "Caption " + suggestionID,
		CreativeSnapshot: &MarketingCreativeSnapshot{Caption: "Snapshot " + suggestionID},
	})
	return err
}

func activityStatuses(t *testing.T, gdb *gorm.DB, businessID uint) map[string]MarketingActivity {
	t.Helper()
	var rows []MarketingActivity
	require.NoError(t, gdb.Where("business_id = ?", businessID).Find(&rows).Error)
	out := make(map[string]MarketingActivity, len(rows))
	for _, row := range rows {
		out[row.SuggestionID] = row
	}
	return out
}

// Migration 000001 lets marketing_activities hold the review handoff statuses.
// The database is walked back to the 1.0.3 schema (proven by its fingerprint),
// given rows, and upgraded the way startup does it.
func TestMigration001_MarketingActivityStatuses(t *testing.T) {
	pg := startGenesisPostgres(t)
	head, err := LatestMigrationVersion(migrationsDir(t))
	require.NoError(t, err)
	freshSHA, err := VerifySchemaFingerprint(pg.DB, head)
	require.NoError(t, err)

	m, err := migrate.New("file://"+migrationsDir(t), pg.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	downToBaseline := func() {
		t.Helper()
		require.NoError(t, m.Down())
		_, _, err := m.Version()
		require.True(t, errors.Is(err, migrate.ErrNilVersion))
		sha, err := SchemaFingerprintSHA(pg.DB)
		require.NoError(t, err)
		require.Equal(t, release103Fingerprint, sha, "down must land exactly on the 1.0.3 schema")
		require.NoError(t, VerifySchemaAtVersion(pg.DB, 0))
	}
	upgrade := func() {
		t.Helper()
		class, err := ClassifyDatabase(pg.DB)
		require.NoError(t, err)
		require.Equal(t, DBVersioned, class)
		host, port, user, pass, name, sslmode, err := parsePostgresDSN(pg.DSN)
		require.NoError(t, err)
		require.NoError(t, RunMigrations(host, port, user, pass, name, sslmode, migrationsDir(t)))
		require.NoError(t, VerifySchemaAtVersion(pg.DB, head))
		sha, err := VerifySchemaFingerprint(pg.DB, head)
		require.NoError(t, err)
		require.Equal(t, freshSHA, sha, "an upgraded database must match a fresh one")
	}

	// A 1.0.3 database with data. It rejects the review statuses. The venue is
	// created first: the current model has columns that schema lacks.
	business := seedGenesisBusiness(t, pg.DB, "mig001")
	downToBaseline()
	require.NoError(t, recordActivity(pg.DB, business, "posted", "posted"))
	require.NoError(t, recordActivity(pg.DB, business, "dismissed", "dismissed"))
	require.ErrorContains(t, recordActivity(pg.DB, business, "ready", "ready"), "marketing_activities_status_check")
	require.ErrorContains(t, recordActivity(pg.DB, business, "approved", "approved"), "marketing_activities_status_check")
	before := activityStatuses(t, pg.DB, business)

	upgrade()
	require.Equal(t, before, activityStatuses(t, pg.DB, business), "existing rows are untouched")
	require.NoError(t, recordActivity(pg.DB, business, "ready", "ready"))
	require.NoError(t, recordActivity(pg.DB, business, "approved", "approved"))
	require.ErrorContains(t, recordActivity(pg.DB, business, "bogus", "bogus"), "marketing_activities_status_check")
	require.Error(t, VerifySchemaAtVersion(pg.DB, 0), "a 1.0.3 backend refuses the upgraded database")

	// Down keeps the reviewed creatives, as dismissed rows Restore can bring back.
	downToBaseline()
	after := activityStatuses(t, pg.DB, business)
	require.Len(t, after, 4)
	require.Equal(t, before["posted"], after["posted"])
	require.Equal(t, before["dismissed"], after["dismissed"])
	for _, id := range []string{"ready", "approved"} {
		require.Equal(t, "dismissed", after[id].Status)
		require.NotNil(t, after[id].DismissedAt)
		require.Equal(t, "Snapshot "+id, after[id].CreativeSnapshot.Caption)
	}

	upgrade()
	require.Equal(t, after, activityStatuses(t, pg.DB, business))
	require.NoError(t, recordActivity(pg.DB, business, "ready", "ready"))
}
