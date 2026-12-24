package database

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const ownMediaTestKey = "businesses/1/menu-item/0123456789abcdef_dish.png"

func ownMediaTestLookup(_ context.Context, key string) (bool, error) {
	return key == ownMediaTestKey, nil
}

func TestRelativizeMediaURLs(t *testing.T) {
	isOwned := func(key string) bool { return key == ownMediaTestKey }
	const own = "/media/" + ownMediaTestKey
	for in, want := range map[string]string{
		"https://localhost" + own:        own,
		"http://192.168.1.20:3000" + own: own,
		"HTTPS://Old.Example.com" + own:  own,
		own:                              own,
		`["https://a.test` + own + `","https://b.test` + own + `"]`:      `["` + own + `","` + own + `"]`,
		`{"image": "https://old.test` + own + `", "n": 1}`:               `{"image": "` + own + `", "n": 1}`,
		`{"nested":"[\"https://old.test` + own + `\"]"}`:                 `{"nested":"[\"` + own + `\"]"}`,
		`["https://cdn.test/media/x.png","https://old.test` + own + `"]`: `["https://cdn.test/media/x.png","` + own + `"]`,

		// Not ours, or not a plain media URL: untouched.
		"https://cdn.other.com/media/photo.png":      "https://cdn.other.com/media/photo.png",
		"https://old.test" + own + "?v=2":            "https://old.test" + own + "?v=2",
		"https://old.test/sub" + own:                 "https://old.test/sub" + own,
		`{"text":"see https://old.test` + own + `"}`: `{"text":"see https://old.test` + own + `"}`,
		"": "",
	} {
		require.Equal(t, want, relativizeMediaURLs(in, "", isOwned), in)
	}
}

// S3_PUBLIC_BASE_URL may end in "/media" (path-style bucket named media, or a
// CDN path). Its URLs are current and must keep bypassing the backend.
func TestRelativizeOwnMediaURLsKeepsTheConfiguredCDN(t *testing.T) {
	gdb := openOwnMediaSQLite(t)
	const cdn = "https://minio.test/media/" + ownMediaTestKey
	const old = "https://old.test/media/" + ownMediaTestKey
	require.NoError(t, gdb.Exec("INSERT INTO businesses (id, logo, banner_images) VALUES (1, ?, ?)", cdn, `["`+cdn+`","`+old+`"]`).Error)

	changed, err := RelativizeOwnMediaURLs(context.Background(), gdb, "https://minio.test/media/", ownMediaTestLookup)
	require.NoError(t, err)
	require.EqualValues(t, 1, changed)
	var row struct{ Logo, BannerImages string }
	require.NoError(t, gdb.Table("businesses").Where("id = 1").Scan(&row).Error)
	require.Equal(t, cdn, row.Logo)
	require.Equal(t, `["`+cdn+`","/media/`+ownMediaTestKey+`"]`, row.BannerImages)
}

// assertRelativizesEveryColumn runs the repair over one row per column. newRow
// inserts a row holding value and returns its id.
func assertRelativizesEveryColumn(t *testing.T, gdb *gorm.DB, newRow func(col ownMediaColumn, value string) uint) {
	t.Helper()
	ids := map[string]uint{}
	for _, col := range ownMediaColumns {
		value := fmt.Sprintf(`["https://old.test/media/%s", "https://cdn.other.com/media/photo.png"]`, ownMediaTestKey)
		ids[col.table+"."+col.column] = newRow(col, value)
	}
	changed, err := RelativizeOwnMediaURLs(context.Background(), gdb, "", ownMediaTestLookup)
	require.NoError(t, err)
	require.EqualValues(t, len(ownMediaColumns), changed)
	for _, col := range ownMediaColumns {
		var got string
		require.NoError(t, gdb.Table(col.table).Select("CAST("+col.column+" AS TEXT)").
			Where("id = ?", ids[col.table+"."+col.column]).Scan(&got).Error)
		require.JSONEq(t, fmt.Sprintf(`["/media/%s", "https://cdn.other.com/media/photo.png"]`, ownMediaTestKey), got, "%s.%s", col.table, col.column)
	}
	changed, err = RelativizeOwnMediaURLs(context.Background(), gdb, "", ownMediaTestLookup)
	require.NoError(t, err)
	require.Zero(t, changed, "a second run finds nothing")
}

func openOwnMediaSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	columns := map[string]string{}
	for _, col := range ownMediaColumns {
		columns[col.table] += ", " + col.column + " TEXT"
	}
	for table, cols := range columns {
		require.NoError(t, gdb.Exec("CREATE TABLE "+table+" (id INTEGER PRIMARY KEY, updated_at DATETIME"+cols+")").Error)
	}
	return gdb
}

func TestRelativizeOwnMediaURLsCoversEveryColumn(t *testing.T) {
	gdb := openOwnMediaSQLite(t)
	next := uint(0)
	assertRelativizesEveryColumn(t, gdb, func(col ownMediaColumn, value string) uint {
		next++
		require.NoError(t, gdb.Exec("INSERT INTO "+col.table+" (id, "+col.column+") VALUES (?, ?)", next, value).Error)
		return next
	})
	var untouched int64
	require.NoError(t, gdb.Table("menus").Where("updated_at IS NULL").Count(&untouched).Error)
	require.Zero(t, untouched, "guest menu ETags must change with the URLs")
}

func TestRelativizeOwnMediaURLsPagesAndSkipsUnknownKeys(t *testing.T) {
	gdb := openOwnMediaSQLite(t)
	const rows = ownMediaBatch*2 + 5
	for i := 1; i <= rows; i++ {
		require.NoError(t, gdb.Exec("INSERT INTO offers (id, image) VALUES (?, ?)", i, "https://old.test/media/"+ownMediaTestKey).Error)
	}
	const missing = "https://old.test/media/businesses/1/gone.png"
	require.NoError(t, gdb.Exec("INSERT INTO bundles (id, image) VALUES (1, ?)", missing).Error)

	lookupErr := errors.New("bucket unreachable")
	changed, err := RelativizeOwnMediaURLs(context.Background(), gdb, "", func(ctx context.Context, key string) (bool, error) {
		if key != ownMediaTestKey {
			return true, lookupErr
		}
		return true, nil
	})
	require.ErrorIs(t, err, lookupErr)
	require.EqualValues(t, rows, changed)
	var got string
	require.NoError(t, gdb.Table("bundles").Select("image").Where("id = 1").Scan(&got).Error)
	require.Equal(t, missing, got, "a key that could not be confirmed is left alone")
}

// The same on the real schema: every listed column exists, and jsonb columns
// survive the text round trip.
func TestRelativizeOwnMediaURLsCoversEveryColumn_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short (repo container-test convention)")
	}
	gdb := startGenesisPostgres(t).DB
	required := map[string]string{
		"tables":               ", table_code, name) VALUES (?, ?, 'own-media', 'T1')",
		"offers":               ", name, discount_type, discount_value) VALUES (?, ?, 'o', 'percentage', 1)",
		"bundles":              ", name, price) VALUES (?, ?, 'b', 1)",
		"marketing_activities": ", suggestion_id, play, status) VALUES (?, ?, 's', 'dish', 'posted')",
	}
	n := 0
	assertRelativizesEveryColumn(t, gdb, func(col ownMediaColumn, value string) uint {
		n++
		business := seedGenesisBusiness(t, gdb, fmt.Sprintf("own-media-%d", n))
		if col.table == "businesses" {
			require.NoError(t, gdb.Exec("UPDATE businesses SET "+col.column+" = ? WHERE id = ?", value, business).Error)
			return business
		}
		tail, ok := required[col.table]
		if !ok {
			tail = ") VALUES (?, ?)"
		}
		var id uint
		require.NoError(t, gdb.Raw("INSERT INTO "+col.table+" (business_id, "+col.column+tail+" RETURNING id", business, value).Scan(&id).Error)
		return id
	})
}
