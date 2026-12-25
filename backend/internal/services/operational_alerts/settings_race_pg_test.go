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

// A dashboard tab from before order_ready_to_serve existed sends the settings
// without it. That must not turn the notice back on.
func TestUpdateSettingsKeepsAnEventTheCallerDoesNotKnow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	svc := NewService(pg.DB)
	business := &database.Business{
		BusinessId: "alert-old-tab", Name: "Old Tab", OwnerAddress: "0xoldtab",
		SettlementAddr: "0xsettle", TippingAddr: "0xtip", IsActive: true,
	}
	require.NoError(t, pg.DB.Create(business).Error)

	settings, err := svc.GetSettings(ctx, business.ID)
	require.NoError(t, err)
	settings.EventSettings.OrderReadyToServe.Enabled = false
	settings, err = svc.UpdateSettings(ctx, business.ID, *settings, Actor{})
	require.NoError(t, err)
	require.False(t, settings.EventSettings.OrderReadyToServe.Enabled)

	settings.EventSettings.OrderReadyToServe = database.AlertTypeSetting{}
	settings.SoundEnabled = false
	settings, err = svc.UpdateSettings(ctx, business.ID, *settings, Actor{})
	require.NoError(t, err)
	require.False(t, settings.SoundEnabled)
	require.False(t, settings.EventSettings.OrderReadyToServe.Enabled)
}
