//go:build integration

package server

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/auththrottle"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

func startPinPostgres(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	prev := database.GetDB()
	database.SetTestDB(pg.DB)
	InitializeRBAC(database.GetDBWrapper())
	t.Cleanup(func() {
		database.SetTestDB(prev)
		_ = pg.Terminate(ctx)
	})
}

func TestPinGuessesInParallelStopAtTheLimit_PostgresIntegration(t *testing.T) {
	startPinPostgres(t)
	checkParallelPinGuesses(t)
}

// Several backends share only the database, not the in-process turns.
func TestPinGuessesAcrossProcesses_PostgresIntegration(t *testing.T) {
	startPinPostgres(t)
	const processes, limit = 6, 5
	var compared atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range processes {
		throttle := auththrottle.New(database.GetDB(), auththrottle.Config{MaxAttempts: limit})
		for range 10 {
			wg.Go(func() {
				<-start
				err := throttle.Attempt(context.Background(), "staff:1", managerPinThrottleKind, database.ErrPinInvalid, func() error {
					compared.Add(1)
					time.Sleep(20 * time.Millisecond)
					return database.ErrPinInvalid
				})
				var locked *auththrottle.LockedError
				if !errors.Is(err, database.ErrPinInvalid) && !errors.As(err, &locked) {
					t.Errorf("unexpected result: %v", err)
				}
			})
		}
	}
	close(start)
	wg.Wait()
	require.EqualValues(t, limit, compared.Load())
}
