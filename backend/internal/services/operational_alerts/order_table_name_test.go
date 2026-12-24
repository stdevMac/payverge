package operational_alerts

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// tableLookupRecorder keeps the SQL that reads the tables relation.
type tableLookupRecorder struct {
	logger.Interface
	mu         sync.Mutex
	statements []string
}

func (r *tableLookupRecorder) LogMode(logger.LogLevel) logger.Interface { return r }

func (r *tableLookupRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	normalized := strings.ToLower(strings.ReplaceAll(sql, "`", ""))
	if !strings.HasPrefix(normalized, "select") || !strings.Contains(normalized, "tables") {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statements = append(r.statements, normalized)
}

func setupOrderTableNameDB(tb testing.TB, log logger.Interface) (*gorm.DB, database.Bill, database.Bill) {
	tb.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(tb, err)
	require.NoError(tb, db.AutoMigrate(
		&database.Business{},
		&database.Table{},
		&database.Bill{},
		&database.OperationalAlert{},
		&database.OperationalAlertEvent{},
		&database.BusinessAlertSettings{},
	))
	business := database.Business{BusinessId: "order-table-name", Name: "Order Table Name"}
	require.NoError(tb, db.Create(&business).Error)
	table := database.Table{BusinessID: business.ID, Name: "Table 7", TableCode: "order-table-name-7", IsActive: true}
	require.NoError(tb, db.Create(&table).Error)
	atTable := database.Bill{BusinessID: business.ID, TableID: table.ID, BillNumber: "B-TABLE", Status: database.BillStatusOpen}
	require.NoError(tb, db.Omit("Table").Create(&atTable).Error)
	counterID := uint(3)
	atCounter := database.Bill{BusinessID: business.ID, CounterID: &counterID, BillNumber: "B-COUNTER", Status: database.BillStatusOpen}
	require.NoError(tb, db.Omit("Table").Create(&atCounter).Error)
	if log != nil {
		db = db.Session(&gorm.Session{Logger: log})
	}
	return db, atTable, atCounter
}

func orderAlertMetadata(t *testing.T, db *gorm.DB, orderID uint) map[string]any {
	t.Helper()
	var alert database.OperationalAlert
	require.NoError(t, db.Where("resource_id = ? AND alert_type = ?", orderID, database.OperationalAlertTypeOrderNew).First(&alert).Error)
	metadata := map[string]any{}
	require.NoError(t, json.Unmarshal(alert.Metadata, &metadata))
	return metadata
}

func TestCreateOrderNewAlertUsesLoadedTable(t *testing.T) {
	recorder := &tableLookupRecorder{Interface: logger.Discard}
	db, bill, _ := setupOrderTableNameDB(t, recorder)
	loaded := bill
	loaded.Table = database.Table{Name: "Patio 2"}

	require.NoError(t, NewService(db).CreateOrderNewAlert(context.Background(), database.Order{
		ID: 11, BusinessID: bill.BusinessID, BillID: bill.ID, OrderNumber: "A-11", Bill: loaded,
	}))

	assert.Equal(t, "Patio 2", orderAlertMetadata(t, db, 11)["table_name"])
	assert.Empty(t, recorder.statements, "a loaded relation must not cost a query")
}

func TestCreateOrderNewAlertLooksUpTableOnceAndNarrowly(t *testing.T) {
	recorder := &tableLookupRecorder{Interface: logger.Discard}
	db, bill, _ := setupOrderTableNameDB(t, recorder)

	require.NoError(t, NewService(db).CreateOrderNewAlert(context.Background(), database.Order{
		ID: 12, BusinessID: bill.BusinessID, BillID: bill.ID, OrderNumber: "A-12",
	}))

	assert.Equal(t, "Table 7", orderAlertMetadata(t, db, 12)["table_name"])
	require.Len(t, recorder.statements, 1)
	assert.True(t, strings.HasPrefix(recorder.statements[0], "select tables.name from"), recorder.statements[0])
	assert.NotContains(t, recorder.statements[0], "*")
	assert.Contains(t, recorder.statements[0], "business_id")
	assert.Contains(t, recorder.statements[0], "limit 1")
}

func TestCreateOrderNewAlertWithoutTable(t *testing.T) {
	recorder := &tableLookupRecorder{Interface: logger.Discard}
	db, tableBill, counterBill := setupOrderTableNameDB(t, recorder)
	svc := NewService(db)

	require.NoError(t, svc.CreateOrderNewAlert(context.Background(), database.Order{
		ID: 13, BusinessID: counterBill.BusinessID, BillID: counterBill.ID, OrderNumber: "A-13", Bill: counterBill,
	}))
	assert.NotContains(t, orderAlertMetadata(t, db, 13), "table_name")
	assert.Empty(t, recorder.statements, "a loaded bill without a table needs no query")

	require.NoError(t, svc.CreateOrderNewAlert(context.Background(), database.Order{
		ID: 14, BusinessID: counterBill.BusinessID, BillID: counterBill.ID, OrderNumber: "A-14",
	}))
	assert.NotContains(t, orderAlertMetadata(t, db, 14), "table_name")

	// Another venue's bill never lends its table name.
	require.NoError(t, svc.CreateOrderNewAlert(context.Background(), database.Order{
		ID: 15, BusinessID: tableBill.BusinessID + 1, BillID: tableBill.ID, OrderNumber: "A-15",
	}))
	assert.NotContains(t, orderAlertMetadata(t, db, 15), "table_name")
}

func TestCreateOrderNewAlertSurvivesFailedTableLookup(t *testing.T) {
	db, bill, _ := setupOrderTableNameDB(t, nil)
	require.NoError(t, db.Migrator().DropTable(&database.Bill{}))

	require.NoError(t, NewService(db).CreateOrderNewAlert(context.Background(), database.Order{
		ID: 16, BusinessID: bill.BusinessID, BillID: bill.ID, OrderNumber: "A-16",
	}))
	metadata := orderAlertMetadata(t, db, 16)
	assert.Equal(t, "A-16", metadata["order_number"])
	assert.NotContains(t, metadata, "table_name")
}

func BenchmarkCreateOrderNewAlert(b *testing.B) {
	for _, tc := range []struct {
		name   string
		loaded bool
	}{{"LoadedTable", true}, {"Lookup", false}} {
		b.Run(tc.name, func(b *testing.B) {
			db, bill, _ := setupOrderTableNameDB(b, nil)
			svc := NewService(db)
			order := database.Order{BusinessID: bill.BusinessID, BillID: bill.ID, OrderNumber: "A-B"}
			if tc.loaded {
				loaded := bill
				loaded.Table = database.Table{Name: "Table 7"}
				order.Bill = loaded
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				order.ID = uint(i + 1)
				if err := svc.CreateOrderNewAlert(context.Background(), order); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestCreateKitchenReadyAlertNamesTheTable(t *testing.T) {
	db, atTable, atCounter := setupOrderTableNameDB(t, nil)
	svc := NewService(db)
	for orderID, bill := range map[uint]database.Bill{21: atTable, 22: atCounter} {
		require.NoError(t, svc.CreateKitchenReadyAlert(context.Background(), database.Order{
			ID: orderID, BusinessID: bill.BusinessID, BillID: bill.ID, OrderNumber: "A-21",
		}))
	}
	metadata := func(orderID uint) map[string]any {
		var alert database.OperationalAlert
		require.NoError(t, db.Where("resource_id = ? AND alert_type = ?", orderID, database.OperationalAlertTypeKitchenOrderReady).First(&alert).Error)
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(alert.Metadata, &out))
		return out
	}
	assert.Equal(t, "Table 7", metadata(21)["table_name"])
	assert.NotContains(t, metadata(22), "table_name")
}
