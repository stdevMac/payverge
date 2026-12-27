package print

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func setupPrintReceiptBenchDB(b *testing.B) (*gorm.DB, uint, *uint, []database.Bill) {
	b.Helper()
	db, err := gorm.Open(sqlite.Open("file:print-receipt-bench?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		b.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		b.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	b.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&database.Business{},
		&database.Printer{},
		&database.Table{},
		&database.Payment{},
		&database.AlternativePayment{},
		&database.Bill{},
		&database.PrintJob{},
	); err != nil {
		b.Fatalf("auto-migrate: %v", err)
	}

	business := database.Business{
		BusinessId:      "print-bench",
		OwnerAddress:    "owner",
		Name:            "Print Bench",
		SettlementAddr:  "settlement",
		TippingAddr:     "tipping",
		DefaultCurrency: "USD",
	}
	if err := db.Create(&business).Error; err != nil {
		b.Fatalf("create business: %v", err)
	}
	table := database.Table{
		BusinessID: business.ID,
		TableCode:  "print-bench-t01",
		Name:       "T1",
		IsActive:   true,
	}
	if err := db.Create(&table).Error; err != nil {
		b.Fatalf("create table: %v", err)
	}
	locID := uint(1)
	printer := database.Printer{
		BusinessID:   business.ID,
		LocationID:   &locID,
		Name:         "front",
		Role:         "bill",
		Transport:    "browser",
		PaperWidthMM: 80,
		Enabled:      true,
	}
	if err := db.Create(&printer).Error; err != nil {
		b.Fatalf("create printer: %v", err)
	}

	bills := make([]database.Bill, b.N)
	for i := range bills {
		bills[i] = database.Bill{
			BusinessID:     business.ID,
			TableID:        table.ID,
			BillNumber:     fmt.Sprintf("PRINT-BENCH-BILL-%06d", i),
			Items:          `[{"name":"Burger","quantity":1,"subtotal":12}]`,
			Subtotal:       1200,
			TotalAmount:    1200,
			PaidAmount:     1200,
			Status:         database.BillStatusPaid,
			SettlementAddr: "settlement",
			TippingAddr:    "tipping",
		}
	}
	if err := db.CreateInBatches(&bills, 500).Error; err != nil {
		b.Fatalf("create bills: %v", err)
	}

	confirmedAt := time.Date(2026, 5, 23, 12, 0, 0, 0, time.UTC)
	payments := make([]database.Payment, len(bills))
	for i := range bills {
		payments[i] = database.Payment{
			BillID:        bills[i].ID,
			PayerAddr:     "staff_manual",
			Amount:        1200,
			TxHash:        fmt.Sprintf("print-bench-payment-%06d", i),
			Status:        database.PaymentStatusConfirmed,
			PaymentMethod: "cash",
			ConfirmedAt:   &confirmedAt,
		}
	}
	if err := db.CreateInBatches(&payments, 500).Error; err != nil {
		b.Fatalf("create payments: %v", err)
	}

	return db, business.ID, &locID, bills
}

func BenchmarkPrintEnqueueReceipt(b *testing.B) {
	db, businessID, locID, bills := setupPrintReceiptBenchDB(b)
	svc := NewService(db)
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		job, err := svc.Enqueue(ctx, EnqueueParams{
			BusinessID: businessID,
			LocationID: locID,
			Kind:       database.PrintJobKindReceipt,
			SourceType: "bill",
			SourceID:   bills[i].ID,
			Language:   "en",
			CreatedBy:  "bench",
		})
		if err != nil {
			b.Fatalf("enqueue receipt: %v", err)
		}
		if job.Status != database.PrintJobStatusRouted {
			b.Fatalf("status = %s, want routed", job.Status)
		}
	}
}

// BenchmarkPrintBill is the Print button on an open bill, with a printer and
// without one. "enqueue" is the queue step alone.
func BenchmarkPrintBill(b *testing.B) {
	for _, mode := range []string{"enqueue", "printer", "browser"} {
		b.Run(mode, func(b *testing.B) {
			db, businessID, locID, bills := setupPrintReceiptBenchDB(b)
			if err := db.Model(&database.Bill{}).Where("1 = 1").Update("status", database.BillStatusOpen).Error; err != nil {
				b.Fatal(err)
			}
			if mode == "browser" {
				locID = nil // the only printer belongs to a location
			}
			svc := NewService(db)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				params := EnqueueParams{
					BusinessID: businessID, LocationID: locID, Kind: database.PrintJobKindBill,
					SourceType: "bill", SourceID: bills[i].ID, Language: "en", CreatedBy: "bench",
				}
				var err error
				if mode == "enqueue" {
					_, err = svc.Enqueue(context.Background(), params)
				} else {
					_, _, err = svc.PrintBill(context.Background(), params, true)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkLoadFiscalTicketInfo reads the fiscal block of a printed factura A
// (no QR payload, so the reads are not hidden behind the image encoding).
func BenchmarkLoadFiscalTicketInfo(b *testing.B) {
	db, businessID, _, bills := setupPrintReceiptBenchDB(b)
	if err := db.AutoMigrate(&database.FiscalReceipt{}, &database.BusinessFiscalSettings{}); err != nil {
		b.Fatal(err)
	}
	pos, num, providerID, condition := 3, "00000042", "1-3-42", "monotributo"
	if err := db.Create(&database.BusinessFiscalSettings{
		BusinessID: businessID, Country: "AR", Provider: "arca", TaxID: "30123456789",
		TaxCondition: "responsable_inscripto", PointOfSale: &pos,
	}).Error; err != nil {
		b.Fatal(err)
	}
	if err := db.Create(&database.FiscalReceipt{
		BusinessID: businessID, SettingsID: 1, BillID: bills[0].ID, Country: "AR", Provider: "arca",
		Action: "issue", ReceiptType: "factura_a", ReceiptNumber: &num, ProviderReceiptID: &providerID,
		CustomerTaxCondition: &condition, TotalAmountCents: 121000, Currency: "ARS",
		Status: database.FiscalStatusAuthorized,
	}).Error; err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if loadFiscalTicketInfo(context.Background(), db, bills[0].ID, businessID) == nil {
			b.Fatal("expected fiscal block")
		}
	}
}

// BenchmarkPrintEnqueueKitchen is the ticket enqueue of an order approval.
func BenchmarkPrintEnqueueKitchen(b *testing.B) {
	db, businessID, _, bills := setupPrintReceiptBenchDB(b)
	if err := db.AutoMigrate(&database.Order{}, &database.Menu{}); err != nil {
		b.Fatal(err)
	}
	if err := db.Create(&database.Printer{
		BusinessID: businessID, Name: "kitchen", Role: "kitchen", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error; err != nil {
		b.Fatal(err)
	}
	orders := make([]database.Order, b.N)
	for i := range orders {
		orders[i] = database.Order{
			BusinessID: businessID, BillID: bills[i].ID, OrderNumber: fmt.Sprintf("K-%06d", i),
			Items: "[" + changeItemA + "," + changeItemB + "]", Status: database.OrderStatusApproved,
		}
	}
	if err := db.CreateInBatches(&orders, 500).Error; err != nil {
		b.Fatal(err)
	}
	svc := NewService(db)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range orders {
		job, err := svc.Enqueue(context.Background(), EnqueueParams{
			BusinessID: businessID, Kind: database.PrintJobKindKitchen, SourceType: "order",
			SourceID: orders[i].ID, OrderID: &orders[i].ID, Language: "en",
		})
		if err != nil {
			b.Fatal(err)
		}
		if job.Status != database.PrintJobStatusRouted {
			b.Fatalf("status = %s, want routed", job.Status)
		}
	}
}

// BenchmarkRetryWorkerIdleSweep is the 15 s tick with nothing to do.
func BenchmarkRetryWorkerIdleSweep(b *testing.B) {
	db, _, _, _ := setupPrintReceiptBenchDB(b)
	worker := NewRetryWorker(db, nil, RetryWorkerConfig{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := worker.RunOnce(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRetryWorkerWaitingTickets is one sweep over 16 kitchen tickets that
// wait for a printer.
func BenchmarkRetryWorkerWaitingTickets(b *testing.B) {
	db, businessID, _, _ := setupPrintReceiptBenchDB(b)
	if err := db.AutoMigrate(&database.Order{}); err != nil {
		b.Fatal(err)
	}
	if err := db.Create(&database.Printer{BusinessID: businessID, Name: "kitchen", Role: "kitchen", Transport: "browser", PaperWidthMM: 80, Enabled: true}).Error; err != nil {
		b.Fatal(err)
	}
	for i := range 16 {
		order := &database.Order{BusinessID: businessID, OrderNumber: fmt.Sprintf("w-%d", i), Status: database.OrderStatusApproved, Items: "[]"}
		if err := db.Create(order).Error; err != nil {
			b.Fatal(err)
		}
		if err := db.Create(&database.PrintJob{BusinessID: businessID, OrderID: &order.ID, Kind: database.PrintJobKindKitchen, SourceType: "order",
			SourceID: order.ID, Status: database.PrintJobStatusPending, MaxAttempts: 6}).Error; err != nil {
			b.Fatal(err)
		}
	}
	worker := NewRetryWorker(db, nil, RetryWorkerConfig{})
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		b.StopTimer()
		if err := db.Model(&database.PrintJob{}).Where("order_id IS NOT NULL").
			Updates(map[string]interface{}{"status": database.PrintJobStatusPending, "printer_id": nil, "next_attempt_at": nil, "created_at": time.Now()}).Error; err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if n, err := worker.RunOnce(context.Background()); err != nil || n != 16 {
			b.Fatal(n, err)
		}
	}
}
