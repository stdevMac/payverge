package database

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// useGenesisPostgres points the package at a migrated Postgres database.
func useGenesisPostgres(t *testing.T) *testperf.Pg {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short (repo container-test convention)")
	}
	pg := startGenesisPostgres(t)
	previous := db
	SetTestDB(pg.DB)
	t.Cleanup(func() { SetTestDB(previous) })
	return pg
}

func bulkTableNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("Table %d", i+1)
	}
	return names
}

// Requests that arrive together (a double tap, or a retry while the first is
// still running) must create each table once: SQLite has no row locks, so only
// Postgres shows that the venue lock works.
func TestCreateTablesBulk_PostgresConcurrentRequestsCreateEachTableOnce(t *testing.T) {
	pg := useGenesisPostgres(t)
	venue := seedGenesisBusiness(t, pg.DB, "bulk-tables")
	otherVenue := seedGenesisBusiness(t, pg.DB, "bulk-tables-other")

	const requests, tables = 6, 12
	type result struct {
		created, skipped int
		err              error
	}
	results := make([]result, requests+1)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range results {
		businessID := venue
		if i == requests {
			businessID = otherVenue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			created, skipped, err := CreateTablesBulk(businessID, bulkTableNames(tables), 4)
			results[i] = result{len(created), len(skipped), err}
		}()
	}
	close(start)
	wg.Wait()

	winners := 0
	for _, got := range results[:requests] {
		require.NoError(t, got.err)
		require.Equal(t, tables, got.created+got.skipped)
		if got.created > 0 {
			require.Equal(t, tables, got.created, "one request creates the whole batch")
			winners++
		}
	}
	require.Equal(t, 1, winners)
	require.NoError(t, results[requests].err)
	require.Equal(t, tables, results[requests].created, "another venue may use the same names")

	var rows, names int64
	require.NoError(t, pg.DB.Model(&Table{}).Where("business_id = ?", venue).Count(&rows).Error)
	require.NoError(t, pg.DB.Model(&Table{}).Where("business_id = ?", venue).Distinct("name").Count(&names).Error)
	require.EqualValues(t, tables, rows)
	require.EqualValues(t, tables, names)
}

// The same guarantee without depending on timing: a request that finds the venue
// locked waits, and then sees the tables the other one committed.
func TestCreateTablesBulk_PostgresWaitsAndSeesCommittedTables(t *testing.T) {
	pg := useGenesisPostgres(t)
	venue := seedGenesisBusiness(t, pg.DB, "bulk-tables-wait")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first := pg.DB.WithContext(ctx).Begin()
	require.NoError(t, first.Error)
	defer first.Rollback()
	require.NoError(t, first.Exec(`SELECT id FROM businesses WHERE id = ? FOR NO KEY UPDATE`, venue).Error)
	require.NoError(t, first.Create(&Table{BusinessID: venue, TableCode: "WAITFIRST1", Name: "Table 1", IsActive: true}).Error)

	type result struct {
		created []Table
		skipped []string
		err     error
	}
	done := make(chan result, 1)
	go func() {
		created, skipped, err := CreateTablesBulk(venue, bulkTableNames(2), 4)
		done <- result{created, skipped, err}
	}()

	requireBlockedOnLock(t, pg.DB)

	// Service goes on meanwhile: a row that references the venue is not blocked.
	require.NoError(t, pg.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SET LOCAL lock_timeout = '2s'`).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO positions (business_id, name, is_active) VALUES (?, 'Host', TRUE)`, venue).Error
	}))

	require.NoError(t, first.Commit().Error)
	select {
	case got := <-done:
		require.NoError(t, got.err)
		require.Equal(t, []string{"Table 1"}, got.skipped)
		require.Len(t, got.created, 1)
		require.Equal(t, "Table 2", got.created[0].Name)
	case <-time.After(15 * time.Second):
		t.Fatal("bulk creation did not continue after the lock was released")
	}
}

// requireBlockedOnLock waits until a session of this database waits for a lock.
func requireBlockedOnLock(t *testing.T, gdb *gorm.DB) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int64
		err := gdb.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting).Error
		return err == nil && waiting > 0
	}, 10*time.Second, 20*time.Millisecond, "the second request must wait for the first")
}

// A repeated import adds its dishes once, also when the requests overlap and the
// venue has no menu yet.
func TestImportMenuCategoriesOnce_PostgresConcurrentRetries(t *testing.T) {
	pg := useGenesisPostgres(t)
	venue := seedGenesisBusiness(t, pg.DB, "menu-import-once")

	const requests = 6
	replays := make([]bool, requests)
	errs := make([]error, requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			categories := menuImportCategories("Drinks")
			hash, err := MenuImportContentHash(categories)
			if err != nil {
				errs[i] = err
				return
			}
			<-start
			_, replays[i], errs[i] = ImportMenuCategoriesOnce(venue, categories, "same-key", hash)
		}()
	}
	close(start)
	wg.Wait()

	first := 0
	for i := range requests {
		require.NoError(t, errs[i])
		if !replays[i] {
			first++
		}
	}
	require.Equal(t, 1, first)
	require.Equal(t, []string{"Drinks"}, menuCategoryNames(t, venue))

	var menus int64
	require.NoError(t, pg.DB.Model(&Menu{}).Where("business_id = ?", venue).Count(&menus).Error)
	require.EqualValues(t, 1, menus)
}
