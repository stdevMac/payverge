package paidreceipt

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// setupCoveredBill is a bill of 100.00 that guests have paid in part, and a
// second order of 5.00 on it that still waits for approval.
func setupCoveredBill(t testing.TB, taxRate float64, paid int64) (*gorm.DB, *database.Business, *database.Bill, *database.Order) {
	t.Helper()
	db := testdb.OpenSQLite(t, &gorm.Config{})
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&database.Business{}, &database.Bill{}, &database.BillHistoryEvent{}, &database.Order{},
		&database.DeliveryOrder{}, &database.InventorySettings{}, &database.InventoryMovement{}, &database.Menu{}, &database.Counter{},
		&database.BillSplitShare{}, &database.AlternativePayment{}, &database.Payment{},
		&database.Printer{}, &database.PrintJob{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{},
	))
	// AutoMigrate cannot build this one on SQLite (gen_random_uuid default).
	require.NoError(t, db.Exec(`CREATE TABLE bill_items (id TEXT PRIMARY KEY, bill_id INTEGER NOT NULL, menu_item_id TEXT DEFAULT '',
		name TEXT NOT NULL, price REAL NOT NULL, quantity INTEGER NOT NULL, options TEXT, item_type TEXT DEFAULT 'menu_item',
		bundle_id INTEGER, parent_bundle_id INTEGER, source_offer_id INTEGER, discount_terms TEXT, order_id INTEGER, subtotal REAL NOT NULL, created_at DATETIME)`).Error)
	previous := database.GetDB()
	database.SetTestDB(db)
	database.SetBillPaidWithoutPaymentHook(QueueInSettlement)
	t.Cleanup(func() { database.SetTestDB(previous); database.SetBillPaidWithoutPaymentHook(nil) })

	business := &database.Business{BusinessId: "covered", Name: "Covered", TaxRate: taxRate, IsActive: true, DefaultCurrency: "USD"}
	require.NoError(t, db.Create(business).Error)
	require.NoError(t, db.Create(&database.Printer{
		BusinessID: business.ID, Name: "front", Role: "bill", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)
	bill := &database.Bill{BusinessID: business.ID, BillNumber: "C-1", Status: database.BillStatusOpen, Items: "[]"}
	require.NoError(t, db.Create(bill).Error)
	order := func(number, items string) *database.Order {
		o := &database.Order{BusinessID: business.ID, BillID: bill.ID, OrderNumber: number, Status: database.OrderStatusPending, Items: items}
		require.NoError(t, db.Create(o).Error)
		return o
	}
	first := order("1", `[{"id":"o1","menu_item_name":"Milanesa","price":100,"quantity":1,"subtotal":100}]`)
	require.NoError(t, database.UpdateOrderStatus(first.ID, database.OrderStatusApproved, "s", ""))
	second := order("2", `[{"id":"o2","menu_item_name":"Flan","price":5,"quantity":1,"subtotal":5}]`)
	require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"paid_amount": paid, "status": database.BillStatusPartial}).Error)
	return db, business, bill, second
}

func receipts(t *testing.T, db *gorm.DB, billID uint) []database.PrintJob {
	t.Helper()
	var jobs []database.PrintJob
	require.NoError(t, db.Where("kind = ? AND source_type = ? AND source_id = ?", database.PrintJobKindReceipt, "bill", billID).Find(&jobs).Error)
	return jobs
}

func requirePaid(t *testing.T, db *gorm.DB, bill *database.Bill) {
	t.Helper()
	require.NoError(t, db.First(bill, bill.ID).Error)
	require.Equal(t, database.BillStatusPaid, bill.Status)
}

// A bill that an approval or a cancellation settles gets its receipt like one
// that a payment settles.
func TestReceiptOfABillSettledWithoutAPayment(t *testing.T) {
	settle := map[string]func(t *testing.T) (*gorm.DB, *database.Bill){
		"unpaid order cancelled": func(t *testing.T) (*gorm.DB, *database.Bill) {
			db, _, bill, order := setupCoveredBill(t, 0, 10000)
			require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "s", ""))
			require.Empty(t, receipts(t, db, bill.ID))
			require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, "s", "out"))
			return db, bill
		},
		"order approved after the tax was lowered": func(t *testing.T) (*gorm.DB, *database.Bill) {
			db, business, bill, order := setupCoveredBill(t, 20, 10500)
			require.NoError(t, db.Model(business).Update("tax_rate", 0).Error)
			require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "s", ""))
			return db, bill
		},
	}
	for name, run := range settle {
		t.Run(name, func(t *testing.T) {
			db, bill := run(t)
			requirePaid(t, db, bill)
			jobs := receipts(t, db, bill.ID)
			require.Len(t, jobs, 1)
			require.Equal(t, database.PrintJobStatusPending, jobs[0].Status)
			require.NotNil(t, jobs[0].NextAttemptAt)
			require.WithinDuration(t, time.Now(), *jobs[0].NextAttemptAt, time.Minute, "the print worker takes it on its next sweep")
		})
	}
}

// The receipt is queued once, and a payment-like caller prints it right away.
func TestReceiptQueuedBySettlementIsRoutedByHandleBillPaid(t *testing.T) {
	db, _, bill, order := setupCoveredBill(t, 0, 10000)
	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "s", ""))
	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, "s", "out"))
	requirePaid(t, db, bill)

	result, err := NewService(db).HandleBillPaid(t.Context(), bill, "loyalty_redemption")
	require.NoError(t, err)
	require.Equal(t, StateQueued, result.State)
	jobs := receipts(t, db, bill.ID)
	require.Len(t, jobs, 1)
	require.Equal(t, database.PrintJobStatusRouted, jobs[0].Status)
}

// A bill whose last dish was cancelled sold nothing, so it has no receipt.
func TestNoReceiptWhenNothingWasSold(t *testing.T) {
	db, _, bill, _ := setupCoveredBill(t, 0, 10000)
	for _, b := range []database.Bill{{PaidAmount: 0, TotalAmount: 100}, {PaidAmount: 100, TotalAmount: 0}} {
		b.ID, b.BusinessID, b.Status = bill.ID, bill.BusinessID, database.BillStatusPaid
		QueueInSettlement(db, &b)
	}
	require.Empty(t, receipts(t, db, bill.ID))
	var alerts int64
	require.NoError(t, db.Model(&database.OperationalAlert{}).Count(&alerts).Error)
	require.Zero(t, alerts)
}

// The print queue being broken must not keep the bill from being settled.
func TestSettlementSurvivesAFailedReceipt(t *testing.T) {
	db, _, bill, order := setupCoveredBill(t, 0, 10000)
	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "s", ""))
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:no_print", func(tx *gorm.DB) {
		if tx.Statement.Table == "print_jobs" {
			_ = tx.AddError(errors.New("print queue is down"))
		}
	}))
	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, "s", "out"))
	requirePaid(t, db, bill)
	require.Empty(t, receipts(t, db, bill.ID))
	var alert database.OperationalAlert
	require.NoError(t, db.First(&alert).Error)
	require.Equal(t, "Paid receipt needs manual printing", alert.Title)
}

// BenchmarkSettleWithoutPayment approves and cancels an order, which settles its
// bill, with and without queueing the receipt.
func BenchmarkSettleWithoutPayment(b *testing.B) {
	for name, hook := range map[string]func(*gorm.DB, *database.Bill){"without_receipt": nil, "with_receipt": QueueInSettlement} {
		b.Run(name, func(b *testing.B) {
			db, business, _, _ := setupCoveredBill(b, 0, 10000)
			database.SetBillPaidWithoutPaymentHook(hook)
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				bill := &database.Bill{BusinessID: business.ID, BillNumber: fmt.Sprintf("bench-%d", time.Now().UnixNano()), Status: database.BillStatusOpen, Items: "[]"}
				require.NoError(b, db.Create(bill).Error)
				var last database.Order
				for i, items := range []string{`[{"id":"a","menu_item_name":"A","price":100,"quantity":1,"subtotal":100}]`, `[{"id":"b","menu_item_name":"B","price":5,"quantity":1,"subtotal":5}]`} {
					last = database.Order{BusinessID: business.ID, BillID: bill.ID, OrderNumber: fmt.Sprintf("%d-%d", bill.ID, i), Status: database.OrderStatusPending, Items: items}
					require.NoError(b, db.Create(&last).Error)
					require.NoError(b, database.UpdateOrderStatus(last.ID, database.OrderStatusApproved, "s", ""))
				}
				require.NoError(b, db.Model(bill).Updates(map[string]interface{}{"paid_amount": 10000, "status": database.BillStatusPartial}).Error)
				b.StartTimer()
				require.NoError(b, database.UpdateOrderStatus(last.ID, database.OrderStatusOrderCancelled, "s", "out"))
			}
		})
	}
}
