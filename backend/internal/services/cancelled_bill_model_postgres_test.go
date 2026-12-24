//go:build integration_postgres

package services_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

func TestCancelledOrdersAndRefundsInAnyOrder_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	sqlDB, err := pg.DB.DB()
	require.NoError(t, err)
	// Restoring a state replaces whole tables, so foreign keys are off for the
	// one connection.
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, pg.DB.Exec("SET session_replication_role = replica").Error)
	walkCancelledBills(t, pg.DB)
}
