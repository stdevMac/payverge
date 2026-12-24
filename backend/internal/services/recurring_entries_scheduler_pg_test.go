package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// A run date set back to a day that is already posted must move on again. Only
// Postgres aborts the transaction on a unique violation.
func TestProcessDue_PostgresMovesPastAPostedDay(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PostgreSQL recurring entries test in short mode")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	db, previous := pg.DB, database.GetDB()
	database.SetTestDB(db)
	t.Cleanup(func() { database.SetTestDB(previous) })
	business := &database.Business{
		BusinessId: "recurring-pg", Name: "Recurring", OwnerAddress: "0x1", SettlementAddr: "0x2", TippingAddr: "0x3",
		DefaultCurrency: "USD", Timezone: "UTC",
	}
	require.NoError(t, db.Create(business).Error)
	first := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	tmpl := &database.RecurringEntryTemplate{
		BusinessID: business.ID, EntryType: "expense", Category: "rent", AmountCents: 150000, Currency: "USD",
		Description: "Rent", Cadence: "monthly", AnchorDay: 1, NextRunOn: first, Active: true,
	}
	require.NoError(t, db.Create(tmpl).Error)
	scheduler := NewRecurringEntriesScheduler(database.GetDBWrapper())
	run := func(at time.Time, wantNext string, wantEntries int64) {
		t.Helper()
		require.NoError(t, scheduler.ProcessDue(at))
		var row database.RecurringEntryTemplate
		require.NoError(t, db.First(&row, tmpl.ID).Error)
		require.Equal(t, wantNext, row.NextRunOn.Format("2006-01-02"))
		var entries int64
		require.NoError(t, db.Model(&database.ManualLedgerEntry{}).Count(&entries).Error)
		require.Equal(t, wantEntries, entries)
	}
	run(first.Add(time.Hour), "2026-12-01", 1)
	require.NoError(t, db.Model(tmpl).Update("next_run_on", first).Error)
	run(first.Add(2*time.Hour), "2026-12-01", 1)
	run(first.AddDate(0, 1, 0), "2027-01-01", 2)
}
