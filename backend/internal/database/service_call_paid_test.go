package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

// Paying the bill answers "check, please"; a guest who asked for water still waits.
func TestPaidBillEndsOnlyTheCheckCall(t *testing.T) {
	for reason, want := range map[string]OperationalAlertStatus{
		"check": OperationalAlertStatusResolved,
		"water": OperationalAlertStatusOpen,
	} {
		t.Run(reason, func(t *testing.T) {
			testDB := setupBillSplitTestDB(t, nil)
			require.NoError(t, testDB.GetGorm().AutoMigrate(&OperationalAlert{}, &OperationalAlertEvent{}))
			bill := createBillSplitBill(t, testDB, "call-"+reason, 4000)
			require.NoError(t, testDB.GetGorm().Model(bill).Update("table_id", 9).Error)
			call := &OperationalAlert{BusinessID: bill.BusinessID, AlertType: OperationalAlertTypeServiceCall,
				ResourceType: OperationalAlertResourceTypeTable, ResourceID: 9, Status: OperationalAlertStatusOpen,
				Metadata: JSONRawMessage(`{"reason":"` + reason + `","table_name":"9"}`)}
			require.NoError(t, testDB.GetGorm().Create(call).Error)

			_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 1000, 0, "part"), nil)
			require.NoError(t, err)
			require.NoError(t, testDB.GetGorm().First(call, call.ID).Error)
			require.Equal(t, OperationalAlertStatusOpen, call.Status, "the bill is not paid yet")

			_, _, err = CreateConfirmedAlternativePayment(staffCash(bill.ID, 3000, 0, "rest"), nil)
			require.NoError(t, err)
			require.NoError(t, testDB.GetGorm().First(call, call.ID).Error)
			require.Equal(t, want, call.Status)
			require.Contains(t, string(call.Metadata), `"table_name":"9"`)
		})
	}
}

// BenchmarkPayTableBill pays a bill in full. counter is the path before paying
// looked for a "check, please" call; table adds that one indexed read.
func BenchmarkPayTableBill(b *testing.B) {
	for name, tableID := range map[string]uint{"counter": 0, "table": 9} {
		b.Run(name, func(b *testing.B) {
			testDB := setupBillSplitTestDB(b, logger.Discard)
			require.NoError(b, testDB.GetGorm().AutoMigrate(&OperationalAlert{}, &OperationalAlertEvent{}))
			bill := createBillSplitBill(b, testDB, "bench", 4000)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				bill.PaidAmount, bill.Status, bill.ClosedAt, bill.TableID = 0, BillStatusOpen, nil, tableID
				b.StartTimer()
				require.NoError(b, applyBillPaymentAmounts(testDB.GetGorm(), bill, 4000, 0, nil, time.Now()))
			}
		})
	}
}
