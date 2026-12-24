package operational_alerts

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// Two first reads used to both insert the default row, and the loser answered
// 500 on idx_business_alert_settings_business_id.
func TestGetSettingsConcurrentFirstReadsOnPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	svc := NewService(pg.DB)

	for round := 0; round < 5; round++ {
		business := &database.Business{
			BusinessId: fmt.Sprintf("alert-race-%d", round), Name: "Alert Race",
			OwnerAddress: fmt.Sprintf("0xrace%d", round), SettlementAddr: "0xsettle", TippingAddr: "0xtip", IsActive: true,
		}
		require.NoError(t, pg.DB.Create(business).Error)

		const readers = 8
		ids := make([]uint, readers)
		errs := make([]error, readers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range readers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				settings, err := svc.GetSettings(ctx, business.ID)
				errs[i] = err
				if err == nil {
					ids[i] = settings.ID
				}
			}()
		}
		close(start)
		wg.Wait()
		for i := range readers {
			require.NoError(t, errs[i])
			require.NotZero(t, ids[i])
			require.Equal(t, ids[0], ids[i])
		}
	}
}
