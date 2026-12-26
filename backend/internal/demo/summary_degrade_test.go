package demo

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// When the ensure pass fails (e.g. the forced reseed hits an FK blocker),
// the admin demo summary must degrade to the persisted instance — with
// status=failed and last_error populated — instead of an opaque 500 that
// hides why the showroom is stale.
func TestSummaryForAdminSurfacesEnsureFailure(t *testing.T) {
	db := newDemoServiceTestDB(t)
	admin := seedAdmin(t, db, "demo-admin-degrade@example.com")

	svc := NewService(db, Options{Now: fixedNow, SeedVersion: "test-seed-v1", BaselineDays: 2})
	_, err := svc.EnsureForAdmin(context.Background(), admin.ID)
	require.NoError(t, err)

	// Force the next ensure into the reseed path, then sabotage it.
	require.NoError(t, db.Model(&database.DemoInstance{}).
		Where("admin_user_id = ?", admin.ID).
		Update("seed_version", "").Error)
	require.NoError(t, db.Exec("DROP TABLE menus").Error)

	summary, err := svc.SummaryForAdmin(context.Background(), admin.ID, true)
	require.NoError(t, err, "summary must degrade to the persisted instance, not 500")
	require.NotNil(t, summary.Instance)
	require.Equal(t, database.DemoInstanceStatusFailed, summary.Instance.Status)
	require.NotEmpty(t, summary.Instance.LastError)
}

// Leaving the page used to cancel the creation, and the failure was written with
// the same cancelled context: nothing recorded what happened. On a first run the
// instance row rolls back too, so the record has to be inserted again.
func TestEnsureForAdminRecordsFailureOfCancelledFirstRun(t *testing.T) {
	// A cancelled query closes its connection while its transaction may still be
	// rolling back. In a file the next write waits for that; the shared in-memory
	// database refuses it at once with "database table is locked".
	db := openDemoServiceTestDB(t, "file:"+filepath.Join(t.TempDir(), "demo.db")+"?_busy_timeout=10000&_journal_mode=WAL")
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	admin := seedAdmin(t, db, "demo-admin-cancelled@example.com")
	svc := NewService(db, Options{Now: fixedNow, SeedVersion: "test-seed-v1", BaselineDays: 2})

	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:cancel", func(tx *gorm.DB) {
		if tx.Statement.Table == "businesses" {
			cancel()
		}
	}))
	_, err = svc.EnsureForAdmin(ctx, admin.ID)
	require.Error(t, err)
	require.NoError(t, db.Callback().Create().Remove("test:cancel"))

	var instance database.DemoInstance
	require.NoError(t, db.Where("admin_user_id = ?", admin.ID).First(&instance).Error)
	require.Equal(t, database.DemoInstanceStatusFailed, instance.Status)
	require.Contains(t, instance.LastError, "context canceled")
	require.Nil(t, instance.PrimaryBusinessID)

	ready, err := svc.EnsureForAdmin(context.Background(), admin.ID)
	require.NoError(t, err)
	require.Equal(t, database.DemoInstanceStatusReady, ready.Status)
	require.NotNil(t, ready.LastSimulatedBusinessDate)
	require.Empty(t, ready.LastError)
}
