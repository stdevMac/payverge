package database

import (
	"fmt"
	"testing"

	"gorm.io/gorm/logger"
)

// BenchmarkEndBill is a void or a close of a bill, with and without a delivery.
func BenchmarkEndBill(b *testing.B) {
	void := func(id uint) error { _, err := VoidBill(id, "owner", "the guest rang"); return err }
	b.Run("void/table", func(b *testing.B) { benchmarkEndBill(b, false, 9_800, void) })
	b.Run("void/delivery", func(b *testing.B) { benchmarkEndBill(b, true, 9_800, void) })
	b.Run("close/table", func(b *testing.B) { benchmarkEndBill(b, false, 0, CloseBill) })
}

func benchmarkEndBill(b *testing.B, delivery bool, total int64, end func(billID uint) error) {
	setupStaffBesideQuotes(b)
	if err := db.AutoMigrate(&DeliveryOrder{}, &DeliveryDriver{}, &DeliveryStatusHistory{}, &OperationalAlert{}, &OperationalAlertEvent{}); err != nil {
		b.Fatal(err)
	}
	db.Logger = db.Logger.LogMode(logger.Silent)
	ids := make([]uint, b.N)
	for i := range ids {
		bill := &Bill{BusinessID: 1, TableID: uint(i + 1), BillNumber: fmt.Sprintf("EB-%d", i), Status: BillStatusOpen, Items: "[]", Subtotal: total, TotalAmount: total}
		if delivery {
			bill.TableID = 0
		}
		if err := db.Create(bill).Error; err != nil {
			b.Fatal(err)
		}
		order := &Order{BusinessID: 1, BillID: bill.ID, OrderNumber: bill.BillNumber, Status: OrderStatusPending, Items: "[]"}
		if err := db.Create(order).Error; err != nil {
			b.Fatal(err)
		}
		if delivery {
			if err := db.Create(&DeliveryOrder{BusinessID: 1, BillID: bill.ID, OrderID: &order.ID, DeliveryNumber: bill.BillNumber, Status: DeliveryStatusConfirmed}).Error; err != nil {
				b.Fatal(err)
			}
		}
		ids[i] = bill.ID
	}
	b.ReportAllocs()
	b.ResetTimer()
	for _, id := range ids {
		if err := end(id); err != nil {
			b.Fatal(err)
		}
	}
}
