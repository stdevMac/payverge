// Package testdb opens throwaway in-memory SQLite databases for tests.
// It is not used by production code paths.
package testdb

import (
	"fmt"
	"sync/atomic"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

var sequence atomic.Uint64

// OpenSQLite opens an empty in-memory database that no other test can see and
// closes it when the test ends.
//
// A shared-cache in-memory database lives as long as one connection to it is
// open, and every open of the same name in the process sees the same rows. A
// fixed name, or t.Name() under `go test -count`, therefore hands a test the
// rows of an earlier one. Every call here uses a new name instead.
func OpenSQLite(t testing.TB, config *gorm.Config) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:testdb-%d?mode=memory&cache=shared&_busy_timeout=5000", sequence.Add(1))
	db, err := gorm.Open(sqlite.Open(dsn), config)
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
