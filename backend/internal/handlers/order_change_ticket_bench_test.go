package handlers

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	print "github.com/stdevmac/payverge/backend/internal/services/print"
)

const (
	changeTicketLineA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	changeTicketLineB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// setupOrderChangeTicketDB opens an isolated database, wires the shared print
// service the way main.go does, and returns the venue.
func setupOrderChangeTicketDB(tb testing.TB) (*gorm.DB, *database.Business) {
	tb.Helper()
	dsn := fmt.Sprintf("file:change_ticket_%d?mode=memory&cache=shared&_busy_timeout=5000", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(tb, err)
	sqlDB, err := db.DB()
	require.NoError(tb, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(tb, db.AutoMigrate(
		&database.Business{}, &database.Table{}, &database.Menu{}, &database.Offer{},
		&database.Bill{}, &database.BillHistoryEvent{}, &database.Payment{},
		&database.AlternativePayment{}, &database.Order{}, &database.DeliveryOrder{},
		&database.InventorySettings{}, &database.InventoryItem{}, &database.InventoryRecipe{},
		&database.InventoryMovement{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{},
		&database.Printer{}, &database.PrintJob{},
	))
	// BillItem's gen_random_uuid() default is Postgres-only, so SQLite needs the
	// table spelled out.
	require.NoError(tb, db.Exec(`CREATE TABLE bill_items (
		id TEXT PRIMARY KEY, bill_id INTEGER NOT NULL, menu_item_id TEXT DEFAULT '',
		name TEXT NOT NULL, price REAL NOT NULL, quantity INTEGER NOT NULL, options TEXT,
		item_type TEXT DEFAULT 'menu_item', bundle_id INTEGER, parent_bundle_id INTEGER,
		source_offer_id INTEGER, discount_terms TEXT, order_id INTEGER, subtotal REAL NOT NULL, created_at DATETIME
	)`).Error)
	business := &database.Business{
		BusinessId: "biz-" + tb.Name(), OwnerAddress: "0xowner", Name: "Test Bistro",
		SettlementAddr: "0xsettle", TippingAddr: "0xtip", DefaultLanguage: "es",
	}
	require.NoError(tb, db.Create(business).Error)

	previousDB := database.GetDB()
	database.SetTestDB(db)
	previousService := sharedPrintService
	SetSharedPrintService(print.NewService(db))
	tb.Cleanup(func() {
		SetSharedPrintService(previousService)
		database.SetTestDB(previousDB)
		_ = sqlDB.Close()
	})
	return db, business
}

func addTicketPrinter(tb testing.TB, db *gorm.DB, businessID uint, role string) {
	tb.Helper()
	require.NoError(tb, db.Create(&database.Printer{
		BusinessID: businessID, Name: role, Role: role, Transport: "browser",
		PaperWidthMM: 80, Enabled: true,
	}).Error)
}

// seedApprovedOrder stores an approved two-line order with its bill lines, and
// its kitchen print job when ticketed.
func seedApprovedOrder(tb testing.TB, db *gorm.DB, business *database.Business, suffix string, ticketed bool) (*database.Bill, *database.Order) {
	tb.Helper()
	table := &database.Table{BusinessID: business.ID, TableCode: "tbl-" + suffix, Name: "Table 4"}
	require.NoError(tb, db.Create(table).Error)
	bill := &database.Bill{
		BusinessID: business.ID, TableID: table.ID, BillNumber: "B-" + suffix,
		Status: database.BillStatusOpen, SettlementAddr: "0xsettle", TippingAddr: "0xtip",
		Subtotal: 2800, TotalAmount: 2800, Items: "[]",
	}
	require.NoError(tb, db.Create(bill).Error)
	now := time.Now()
	order := &database.Order{
		BillID: bill.ID, BusinessID: business.ID, OrderNumber: "O-" + suffix,
		Status: database.OrderStatusApproved, ApprovedAt: &now,
		Items: `[{"id":"` + changeTicketLineA + `","menu_item_id":"menu-a","menu_item_name":"Milanesa","quantity":2,"price":10,"subtotal":20,` +
			`"options":[{"name":"Sin sal"}],"special_requests":"bien cocida"},` +
			`{"id":"` + changeTicketLineB + `","menu_item_id":"menu-b","menu_item_name":"Ensalada","quantity":1,"price":8,"subtotal":8}]`,
	}
	require.NoError(tb, db.Create(order).Error)
	orderID := order.ID
	require.NoError(tb, db.Create(&[]database.BillItem{
		{ID: changeTicketLineA, BillID: bill.ID, MenuItemID: "menu-a", Name: "Milanesa", Price: 10, Quantity: 2, Subtotal: 20, ItemType: "menu_item", OrderID: &orderID},
		{ID: changeTicketLineB, BillID: bill.ID, MenuItemID: "menu-b", Name: "Ensalada", Price: 8, Quantity: 1, Subtotal: 8, ItemType: "menu_item", OrderID: &orderID},
	}).Error)
	if ticketed {
		require.NoError(tb, db.Create(&database.PrintJob{
			BusinessID: business.ID, OrderID: &orderID, Kind: database.PrintJobKindKitchen,
			SourceType: "order", SourceID: orderID, Status: database.PrintJobStatusPrinted, MaxAttempts: 6,
		}).Error)
	}
	return bill, order
}

// BenchmarkCancelOrderKitchenTicket measures the staff cancel path for a venue
// with no kitchen printer and for one whose kitchen already has the ticket.
func BenchmarkCancelOrderKitchenTicket(b *testing.B) {
	for _, tc := range []struct {
		name    string
		printer bool
	}{{"no_printer", false}, {"ticketed", true}} {
		b.Run(tc.name, func(b *testing.B) {
			db, business := setupOrderChangeTicketDB(b)
			if tc.printer {
				addTicketPrinter(b, db, business.ID, "kitchen")
			}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				// Clear the previous iteration so each cancel sees the same table sizes.
				for _, table := range []string{"orders", "bills", "bill_items", "tables", "print_jobs", "bill_history_events"} {
					require.NoError(b, db.Exec("DELETE FROM ?", clause.Table{Name: table}).Error)
				}
				_, order := seedApprovedOrder(b, db, business, fmt.Sprintf("%d", i), tc.printer)
				b.StartTimer()
				if err := database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, "staff@example.com", "guest left"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
