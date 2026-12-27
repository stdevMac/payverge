package database

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

// searchedBillNumbers lists what the operator's bill search finds, newest first.
func searchedBillNumbers(t testing.TB, businessID uint, search string) []string {
	t.Helper()
	result, err := GetBillListRowsByBusinessIDFilteredPaginated(
		businessID, BillListFilters{Search: search}, PaginationParams{Page: 1, PageSize: 50},
	)
	require.NoError(t, err)
	numbers := []string{}
	for _, row := range result.Data {
		numbers = append(numbers, row.BillNumber)
	}
	require.EqualValues(t, len(numbers), result.Total)
	return numbers
}

func TestBillSearchFindsWhatTheOperatorSees(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	other := &Business{BusinessId: "bill-search-other", Name: "Other"}
	require.NoError(t, db.Create(other).Error)

	table := func(businessID uint, name string) uint {
		row := &Table{BusinessID: businessID, Name: name, TableCode: fmt.Sprintf("%s-%d", name, businessID), IsActive: true}
		require.NoError(t, db.Create(row).Error)
		return row.ID
	}
	// The ids of these tables are 1 to 4, unlike the numbers in their names.
	patio, nine, seed, plain := table(biz.ID, "Patio Norte"), table(biz.ID, "Mesa 9"), table(biz.ID, "Table 7"), table(biz.ID, "12")
	foreign := table(other.ID, "Patio Norte")
	counter := &Counter{BusinessID: biz.ID, Name: "Barra 3", IsActive: true}
	require.NoError(t, db.Create(counter).Error)

	at := time.Date(2026, 5, 11, 12, 0, 0, 0, time.UTC)
	add := func(id uint, number string, businessID, tableID uint, counterID *uint, cents int64) {
		at = at.Add(-time.Minute)
		shown := int64(id + 400)
		require.NoError(t, db.Create(&Bill{
			ID: id, BusinessID: businessID, BillNumber: number, DisplayNumber: &shown, Status: BillStatusPaid, Items: "[]",
			TableID: tableID, CounterID: counterID, TotalAmount: cents, CreatedAt: at,
		}).Error)
	}
	add(377, "PV-a", biz.ID, patio, nil, 13930000)
	add(378, "PV-b", biz.ID, nine, nil, 29000)
	add(379, "PV-c", biz.ID, seed, nil, 123456)
	add(380, "PV-d", biz.ID, plain, nil, 5000)
	add(381, "PV-e", biz.ID, 0, &counter.ID, 6000)
	add(500, "PV-f", other.ID, foreign, nil, 29000)

	for search, want := range map[string][]string{
		// The number on the bill. Its database id means nothing to the operator.
		"777": {"PV-a"}, "#778": {"PV-b"}, "# 779": {"PV-c"}, "377": {}, "#378": {},
		// A table's database id means nothing to the operator.
		"1": {"PV-d"}, "2": {"PV-d"}, "table 2": {},
		// Places by name, in part and with the word the screen puts before it.
		"patio": {"PV-a"}, "PATIO NORTE": {"PV-a"}, "mesa patio": {"PV-a"},
		"mesa 9": {"PV-b"}, "table 9": {},
		"mesa 7": {"PV-c"}, "table 7": {"PV-c"},
		"mesa 12": {"PV-d"}, "table 12": {"PV-d"},
		"barra": {"PV-e"}, "mostrador barra": {"PV-e"}, "counter barra 3": {"PV-e"},
		// Amounts as shown in any language.
		"139,300": {"PV-a"}, "139.300": {"PV-a"}, "$139,300.00": {"PV-a"}, "ARS 139.300,00": {"PV-a"},
		"290": {"PV-b"}, "290.00": {"PV-b"}, "290.00 MXN": {"PV-b"}, "US$290": {"PV-b"},
		"1.234,56": {"PV-c"}, "1,234.56": {"PV-c"}, "1234.56": {"PV-c"},
		// Without its cents, as people say it; typed cents are exact.
		"1234": {"PV-c"}, "$1,234": {"PV-c"}, "1234.00": {}, "1235": {}, "1233": {},
		"pv-b": {"PV-b"}, "%": {}, "13,93": {}, "nothing": {},
	} {
		assert.Equal(t, want, searchedBillNumbers(t, biz.ID, search), "search %q", search)
	}
	assert.Equal(t, []string{"PV-f"}, searchedBillNumbers(t, other.ID, "patio"))
}

// One small lookup of the venue's places, then the usual COUNT and page query
// with plain ids that Postgres can take to its indexes. Never a name comparison
// for each bill, and nothing extra for a list without a search.
func TestBillSearchAccessShape(t *testing.T) {
	recorder := &orderListSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	require.NoError(t, db.Create(&Table{BusinessID: biz.ID, Name: "Patio", TableCode: "p", IsActive: true}).Error)
	db.Logger = recorder

	selects := func(search string) []string {
		recorder.statements = nil
		searchedBillNumbers(t, biz.ID, search)
		var found []string
		for _, statement := range recorder.statements {
			if strings.HasPrefix(strings.TrimSpace(strings.ToUpper(statement)), "SELECT") {
				found = append(found, statement)
			}
		}
		return found
	}

	require.Len(t, selects(""), 2)
	statements := selects("patio")
	require.Len(t, statements, 3)
	assert.Equal(t, 2, strings.Count(statements[0], fmt.Sprintf("business_id = %d AND", biz.ID)))
	assert.NotContains(t, statements[0], "bills ")
	for _, statement := range statements[1:] {
		assert.Contains(t, statement, "bills.table_id IN (1)")
		assert.NotContains(t, statement, "LOWER(name)")
	}
}

// BenchmarkBillSearchPostgres searches a venue with 20,000 bills on 60 tables.
func BenchmarkBillSearchPostgres(b *testing.B) {
	pg := startGenesisPostgres(b)
	previous := db
	SetTestDB(pg.DB)
	b.Cleanup(func() { SetTestDB(previous) })
	businessID := seedGenesisBusiness(b, pg.DB, "bill-search")
	for _, statement := range []string{
		`INSERT INTO tables (business_id, table_code, name, is_active)
			SELECT @biz, 'bench-' || n, 'Mesa ' || n, true FROM generate_series(1, 60) n`,
		`INSERT INTO bills (business_id, table_id, bill_number, status, items, total_amount, settlement_addr, tipping_addr, created_at, updated_at)
			SELECT @biz, (SELECT min(id) FROM tables) + n % 60, 'BILL-' || md5(n::text), 'paid', '[]', 1000 + n, '', '', now() - n * interval '1 minute', now()
			FROM generate_series(1, 20000) n`,
		`ANALYZE bills`, `ANALYZE tables`, `ANALYZE counters`,
	} {
		require.NoError(b, pg.DB.Exec(strings.ReplaceAll(statement, "@biz", fmt.Sprint(businessID))).Error)
	}
	for _, search := range []string{"", "table 9", "290", "139,300", "patio"} {
		b.Run("search="+search, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := GetBillListRowsByBusinessIDFilteredPaginated(
					businessID, BillListFilters{Search: search}, PaginationParams{Page: 1, PageSize: 50},
				); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
