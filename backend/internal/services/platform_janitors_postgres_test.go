//go:build integration_postgres

package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/crm"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// The janitors use raw SQL, so run them once against the production schema.
func TestPlatformJanitors_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	db := pg.DB
	previous := database.GetDB()
	database.SetTestDB(db)
	t.Cleanup(func() { database.SetTestDB(previous) })

	now := time.Now().UTC()
	old, recent := now.AddDate(0, 0, -91), now.AddDate(0, 0, -1)
	for _, at := range []time.Time{old, old, old, recent} {
		require.NoError(t, db.Exec("INSERT INTO page_views (session_id, page, timestamp) VALUES ('s', '/', ?)", at).Error)
		require.NoError(t, db.Exec("INSERT INTO user_interactions (session_id, page, event_type, timestamp) VALUES ('s', '/', 'click', ?)", at).Error)
		require.NoError(t, db.Exec("INSERT INTO error_logs (source, timestamp) VALUES ('frontend', ?)", at).Error)
	}
	require.NoError(t, db.Exec("INSERT INTO session_summaries (session_id, first_seen, last_seen) VALUES ('old', ?, ?)", old, old).Error)
	n, err := services.RunAnalyticsRetention(ctx, db, services.DefaultAnalyticsRetentionDays, 2, now)
	require.NoError(t, err)
	require.EqualValues(t, 10, n)
	for _, table := range []string{"page_views", "user_interactions", "error_logs"} {
		var left int64
		require.NoError(t, db.Table(table).Count(&left).Error)
		require.EqualValues(t, 1, left)
	}

	_, err = crm.ScrubDeletedCustomerDeliveries(ctx, db, now, 10)
	require.NoError(t, err)
	_, err = database.ListMenuExtractionJobsNeedingWork(now, 0, 10)
	require.NoError(t, err)
	_, err = database.ListMenuExtractionRetriesDue(now, 0, 10)
	require.NoError(t, err)
}
