package events

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// BenchmarkNotifyTableBillChangedByBillID is what each step of an order (accept,
// kitchen, ready, cancel) costs to reach the phones at its table.
func BenchmarkNotifyTableBillChangedByBillID(b *testing.B) {
	db, err := gorm.Open(sqlite.Open("file:notify_table_bench?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		b.Fatal(err)
	}
	if err := db.Exec("DROP TABLE IF EXISTS bills; CREATE TABLE bills (id integer PRIMARY KEY, table_id integer, status text)").Error; err != nil {
		b.Fatal(err)
	}
	if err := db.Exec("INSERT INTO bills VALUES (1, 7, ?)", string(database.BillStatusOpen)).Error; err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := NotifyTableBillChangedByBillID(db, 1); err != nil {
			b.Fatal(err)
		}
	}
}
