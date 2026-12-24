//go:build integration_postgres

package cashregister_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/cashregister"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"

	"github.com/stretchr/testify/require"
)

// SQLite has one writer, so only Postgres shows whether requests that arrive
// together with one key record one movement.
func TestCreateManualMovementConcurrentKey_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	pg, err := genesisdb.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })
	svc := cashregister.NewServiceWithClock(pg.DB, fixedCashRegisterNow)
	business := createCashRegisterBusiness(t, pg.DB, "biz-movement-key-pg")
	session := createOpenCashRegisterSession(t, pg.DB, business.ID, 0, fixedCashRegisterNow())

	run := func(key string, amount func(i int) int64) (ids map[uint]int, reused int) {
		const callers = 12
		var wg sync.WaitGroup
		var mu sync.Mutex
		ids = map[uint]int{}
		start := make(chan struct{})
		for i := range callers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				movement, _, err := svc.CreateManualMovement(context.Background(), cashregister.ManualMovementInput{
					BusinessID: business.ID, SessionID: session.ID, MovementType: database.CashRegisterMovementTypeCashIn,
					AmountCents: amount(i), Reason: "float", IdempotencyKey: key,
				})
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					ids[movement.ID]++
				case errors.Is(err, cashregister.ErrIdempotencyKeyReused):
					reused++
				default:
					t.Errorf("unexpected error: %v", err)
				}
			}()
		}
		close(start)
		wg.Wait()
		return ids, reused
	}
	cashIn := func() int64 {
		var row database.CashRegisterSession
		require.NoError(t, pg.DB.First(&row, session.ID).Error)
		return row.CashInCents
	}

	ids, reused := run("same", func(int) int64 { return 1000 })
	require.Len(t, ids, 1)
	require.Zero(t, reused)
	require.Equal(t, int64(1000), cashIn())

	ids, reused = run("different", func(i int) int64 { return int64(100 * (i + 1)) })
	require.Len(t, ids, 1, "one amount wins")
	require.Equal(t, 11, reused)

	before := cashIn()
	ids, _ = run("", func(int) int64 { return 1000 })
	require.Len(t, ids, 12, "without a key every request counts")
	require.Equal(t, before+12000, cashIn())
}
