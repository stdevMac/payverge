package database

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

// BenchmarkProviderRefund applies small provider refunds to a settled bill of
// ten lines of an order, nothing cancelled. Every one goes through the ledger;
// the closed bill never reopens.
func BenchmarkProviderRefund(b *testing.B) {
	setupOrderTestDB(b)
	db.Logger = logger.Discard
	require.NoError(b, db.AutoMigrate(&Payment{}, &PaymentAdjustment{}, &BusinessRevenueAggregate{}, &OperationalAlert{}, &OperationalAlertEvent{}))
	business := helperBusiness(b, 0, 0)
	bill := helperBill(b, business, nil, 0)
	items := make([]OrderItem, 10)
	for i := range items {
		items[i] = OrderItem{ID: fmt.Sprintf("11111111-1111-4111-8111-%012d", i), MenuItemName: "Dish", Price: 1000, Quantity: 1, Subtotal: 1000}
	}
	order := helperOrder(b, business, bill, items)
	require.NoError(b, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff", ""))
	require.NoError(b, db.Model(&Bill{}).Where("id = ?", bill.ID).
		Updates(map[string]interface{}{"paid_amount": 1000000, "status": BillStatusClosed}).Error)
	require.NoError(b, db.Create(&Payment{BillID: bill.ID, PayerAddr: "guest", Amount: 1000000, TxHash: "plugin_bench", Status: PaymentStatusConfirmed}).Error)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 1; i <= b.N; i++ {
		if _, err := ApplyPluginRefundCumulative("plugin_bench", int64(i)); err != nil {
			b.Fatal(err)
		}
	}
}
