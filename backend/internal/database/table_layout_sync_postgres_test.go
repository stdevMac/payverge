package database

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// Two people editing different tables of one plan at the same time must both
// end up in the stored layout: the space row lock serializes them.
func TestUpdateTableAndLayoutConcurrentEdits_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	gdb := startGenesisPostgres(t).DB
	businessID := seedGenesisBusiness(t, gdb, "layout-sync")
	previousDB := db
	SetTestDB(gdb)
	t.Cleanup(func() { SetTestDB(previousDB) })

	space := &RestaurantSpace{BusinessID: businessID, Name: "Main", SpaceType: "indoor"}
	require.NoError(t, CreateRestaurantSpace(space))
	const edits = 6
	tables := make([]*Table, edits)
	entries := make([]string, edits)
	for i := range tables {
		tables[i] = &Table{
			BusinessID: businessID, Name: "T", TableCode: fmt.Sprintf("SYNC%d", i),
			Capacity: 4, IsActive: true, SpaceID: &space.ID,
		}
		require.NoError(t, gdb.Create(tables[i]).Error)
		entries[i] = fmt.Sprintf(`{"table_id":%d,"name":"T","max_capacity":4,"shape":"square"}`, tables[i].ID)
	}
	layout := JSONRawMessage(`{"schema_version":1,"tables":[` + strings.Join(entries, ",") + `]}`)
	require.NoError(t, gdb.Model(space).Update("draft_layout_json", layout).Error)

	errs := make([]error, edits)
	var wg sync.WaitGroup
	for i, table := range tables {
		wg.Add(1)
		go func() {
			defer wg.Done()
			before := *table
			table.SetSeats(8)
			errs[i] = UpdateTableAndLayout(&before, table, false, true, false)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	var updated int
	require.NoError(t, gdb.Raw(`
		SELECT count(*) FROM restaurant_spaces s, jsonb_array_elements(s.draft_layout_json::jsonb -> 'tables') entry
		WHERE s.id = ? AND (entry ->> 'max_capacity')::int = 8`, space.ID).Scan(&updated).Error)
	require.Equal(t, edits, updated)
	stored, err := GetRestaurantSpaceByID(businessID, space.ID)
	require.NoError(t, err)
	require.Equal(t, space.DraftRevision+edits, stored.DraftRevision)
}
