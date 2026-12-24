package handlers

import (
	"context"
	"fmt"
	"io"
	"log"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins"
)

// BenchmarkReconcilePendingPluginPayments measures one sweep (limit 50) over a
// backlog of 2,000 open provider checkouts, with and without 2,000 older manual
// tenders in front of them. The provider answers "pending" at once, so only our
// own queries are measured. checks/op is how many trackers the sweep really
// asked a provider about.
func BenchmarkReconcilePendingPluginPayments(b *testing.B) {
	for name, manual := range map[string]int{"provider_only": 0, "behind_manual_tenders": 2000} {
		b.Run(name, func(b *testing.B) {
			db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			if err != nil {
				b.Fatal(err)
			}
			if err := db.AutoMigrate(&database.Business{}, &database.Bill{}, &database.AlternativePayment{}); err != nil {
				b.Fatal(err)
			}
			database.SetTestDB(db)
			business := &database.Business{Name: "bench", BusinessId: "bench"}
			if err := db.Create(business).Error; err != nil {
				b.Fatal(err)
			}
			bill := &database.Bill{BusinessID: business.ID, BillNumber: "bench", Items: "[]", TotalAmount: 1000}
			if err := db.Create(bill).Error; err != nil {
				b.Fatal(err)
			}
			rows := make([]database.AlternativePayment, 0, manual+2000)
			for i := 0; i < manual+2000; i++ {
				method, age := "cash", 72*time.Hour
				if i >= manual {
					method, age = "bench-provider", 24*time.Hour
				}
				at := time.Now().Add(-age)
				rows = append(rows, database.AlternativePayment{
					BillID: bill.ID, ParticipantAddr: fmt.Sprintf("p-%d", i), Amount: 100, BillAmountCents: 100,
					PaymentMethod: database.AlternativePaymentMethod(method), Status: database.AltPaymentStatusPending,
					CreatedAt: at, UpdatedAt: at,
				})
			}
			if err := db.CreateInBatches(rows, 200).Error; err != nil {
				b.Fatal(err)
			}
			plugin := &testPaymentPlugin{name: "bench-provider", status: "pending"}
			plugins.GlobalRegistry.RegisterPlugin(plugin)
			defer plugins.GlobalRegistry.UnregisterPlugin("bench-provider")
			log.SetOutput(io.Discard)

			handler := &PluginHandlers{}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				handler.ReconcilePendingPluginPayments(context.Background(), 50)
			}
			b.ReportMetric(float64(plugin.statusCalls)/float64(b.N), "checks/op")
		})
	}
}
