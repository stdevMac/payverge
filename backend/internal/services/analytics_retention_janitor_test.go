package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func setupAnalyticsRetentionDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, table := range []string{"page_views", "user_interactions", "error_logs"} {
		require.NoError(t, db.Exec("CREATE TABLE ? (id integer primary key, timestamp datetime)", clause.Table{Name: table}).Error)
	}
	require.NoError(t, db.Exec("CREATE TABLE session_summaries (session_id text primary key, first_seen datetime, last_seen datetime)").Error)
	return db
}

func TestRunAnalyticsRetentionDeletesOnlyExpiredRows(t *testing.T) {
	db := setupAnalyticsRetentionDB(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	old, recent := now.AddDate(0, 0, -91), now.AddDate(0, 0, -89)
	for _, table := range []string{"page_views", "user_interactions", "error_logs"} {
		for i := 0; i < 5; i++ {
			require.NoError(t, db.Exec("INSERT INTO ? (timestamp) VALUES (?)", clause.Table{Name: table}, old).Error)
		}
		require.NoError(t, db.Exec("INSERT INTO ? (timestamp) VALUES (?)", clause.Table{Name: table}, recent).Error)
	}
	for id, seen := range map[string][2]time.Time{"ended": {old, old}, "still-used": {old, recent}, "new": {recent, recent}} {
		require.NoError(t, db.Exec("INSERT INTO session_summaries VALUES (?, ?, ?)", id, seen[0], seen[1]).Error)
	}

	n, err := RunAnalyticsRetention(context.Background(), db, 0, 2, now)
	require.NoError(t, err)
	require.Zero(t, n, "0 days keeps everything")

	// Batch size 2 over 5 expired rows: the pass must loop.
	n, err = RunAnalyticsRetention(context.Background(), db, DefaultAnalyticsRetentionDays, 2, now)
	require.NoError(t, err)
	require.EqualValues(t, 16, n)
	for _, table := range []string{"page_views", "user_interactions", "error_logs"} {
		var left int64
		require.NoError(t, db.Table(table).Count(&left).Error)
		require.EqualValues(t, 1, left, table)
	}
	var sessions []string
	require.NoError(t, db.Table("session_summaries").Order("session_id").Pluck("session_id", &sessions).Error)
	require.Equal(t, []string{"new", "still-used"}, sessions)
}

func TestRunAnalyticsRetentionBoundsEveryDelete(t *testing.T) {
	db := setupAnalyticsRetentionDB(t)
	var statements []string
	require.NoError(t, db.Callback().Raw().After("gorm:raw").Register("capture", func(tx *gorm.DB) {
		statements = append(statements, tx.Statement.SQL.String())
	}))
	_, err := RunAnalyticsRetention(context.Background(), db, 90, 500, time.Now())
	require.NoError(t, err)
	require.Len(t, statements, len(analyticsRetentionTables))
	for _, sql := range statements {
		require.True(t, strings.HasPrefix(sql, "DELETE FROM ") && strings.Contains(sql, "LIMIT"), sql)
	}
}
