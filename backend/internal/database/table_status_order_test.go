package database

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

// The board must not reshuffle when a table is edited, so the list has an
// explicit order. SQLite happens to return rows by id, so the SQL is checked too.
func TestGetTablesWithStatusHasAStableOrder(t *testing.T) {
	recorder := &tableListSQLRecorder{Interface: logger.Discard}
	businessID := setupTableStatusPerfDB(t, recorder)
	recorder.statements = nil

	rows, err := GetTablesWithStatus(businessID, false)
	require.NoError(t, err)
	var last uint
	for _, row := range rows {
		table := row["table"].(Table)
		require.Greater(t, table.ID, last)
		last = table.ID
	}
	require.NotEmpty(t, recorder.statements)
	require.True(t, strings.HasSuffix(recorder.statements[0], "ORDER BY id"), recorder.statements[0])
}

type tableListSQLRecorder struct {
	logger.Interface
	statements []string
}

func (r *tableListSQLRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	r.statements = append(r.statements, sql)
}
