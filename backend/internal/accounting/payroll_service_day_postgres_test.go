//go:build integration_postgres

package accounting

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// The Postgres day expression files payroll paid before the cutoff under the day before.
func TestTimeseriesPayrollFollowsServiceDay_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(previous) })

	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	business := &database.Business{
		BusinessId: "payroll-service-day", OwnerAddress: "0x1111111111111111111111111111111111111111",
		Name: "Late Bar", SettlementAddr: "0x2222222222222222222222222222222222222222",
		TippingAddr: "0x3333333333333333333333333333333333333333", Timezone: loc.String(),
		ServiceDayStartMinute: 240, IsActive: true,
	}
	require.NoError(t, pg.DB.Create(business).Error)
	at := func(day, hour int) time.Time { return time.Date(2026, 8, day, hour, 30, 0, 0, loc) }
	for i, paidAt := range []time.Time{at(15, 1), at(15, 5)} {
		paidAt = paidAt.UTC()
		period := time.Date(2026, 8, i+1, 0, 0, 0, 0, time.UTC)
		require.NoError(t, pg.DB.Create(&database.PayrollRun{
			BusinessID: business.ID, PeriodStart: period, PeriodEnd: period, Currency: "USD",
			Status: database.PayrollRunStatusPaid, PaidAt: &paidAt, NetTotal: int64(i+1) * 10000,
		}).Error)
	}

	midnight := func(day int) time.Time { return time.Date(2026, 8, day, 0, 0, 0, 0, loc) }
	cutoff := func(day int) time.Time { return time.Date(2026, 8, day, 4, 0, 0, 0, loc) }
	series, err := NewService(database.GetDBWrapper()).GetTimeseriesWithServiceDay(
		business.ID, midnight(14), midnight(16), cutoff(14), cutoff(16), loc, 240)
	require.NoError(t, err)
	require.Len(t, series.Series, 2)
	require.InDelta(t, 100, series.Series[0].Payroll, 0.001)
	require.InDelta(t, 200, series.Series[1].Payroll, 0.001)
}
