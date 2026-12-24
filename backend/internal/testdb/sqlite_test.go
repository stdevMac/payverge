package testdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestOpenSQLiteGivesEachCallItsOwnDatabase(t *testing.T) {
	for range 2 {
		db := OpenSQLite(t, &gorm.Config{})
		// Fails on the second pass if the first database is still visible.
		require.NoError(t, db.Exec("CREATE TABLE marker (id INTEGER)").Error)
	}
}

func TestOpenSQLiteSharesOneDatabaseBetweenItsConnections(t *testing.T) {
	db := OpenSQLite(t, &gorm.Config{})
	require.NoError(t, db.Exec("CREATE TABLE marker (id INTEGER)").Error)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	first, err := sqlDB.Conn(t.Context())
	require.NoError(t, err)
	defer func() { _ = first.Close() }()
	second, err := sqlDB.Conn(t.Context())
	require.NoError(t, err)
	defer func() { _ = second.Close() }()

	_, err = first.ExecContext(t.Context(), "INSERT INTO marker VALUES (1)")
	require.NoError(t, err)
	var rows int
	require.NoError(t, second.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM marker").Scan(&rows))
	require.Equal(t, 1, rows)
}

func TestOpenSQLiteClosesTheDatabaseWithTheTest(t *testing.T) {
	var db *gorm.DB
	t.Run("inner", func(t *testing.T) { db = OpenSQLite(t, &gorm.Config{}) })
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.Error(t, sqlDB.Ping())
}
