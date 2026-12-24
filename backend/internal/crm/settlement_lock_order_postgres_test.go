//go:build integration_postgres

package crm

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// Guest checkout locks the table and then the bill. A visit that takes the bill
// first and needs the table for its foreign key deadlocks with it.
func TestSettlementVisitLocksTheTableBeforeTheBill(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	db := pg.DB

	business := database.Business{BusinessId: "visit-locks", Name: "Locks", OwnerAddress: "0x1", SettlementAddr: "0x2", TippingAddr: "0x3", IsActive: true, CRMEnabled: true}
	require.NoError(t, db.Create(&business).Error)
	table := database.Table{BusinessID: business.ID, TableCode: "LOCKS", Name: "1", IsActive: true}
	require.NoError(t, db.Create(&table).Error)
	customer := database.Customer{Email: "visit-locks@example.com", PasswordHash: "x", Name: "Guest", IsActive: true}
	require.NoError(t, db.Create(&customer).Error)
	require.NoError(t, db.Create(&database.CustomerBusiness{CustomerID: customer.ID, BusinessID: business.ID, IsActive: true}).Error)
	bill := database.Bill{BusinessID: business.ID, TableID: table.ID, BillNumber: "LOCKS-1", Status: database.BillStatusPaid, Items: "[]",
		TotalAmount: 1000, PaidAmount: 1000, SettlementAddr: "0x2", TippingAddr: "0x3", CRMCustomerID: &customer.ID}
	require.NoError(t, db.Create(&bill).Error)

	visit := make(chan error, 1)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT id FROM tables WHERE id = ? FOR UPDATE", table.ID).Error; err != nil {
			return err
		}
		go func() { visit <- NewService(db).RecordBillSettlementVisit(bill.ID) }()
		require.Eventually(t, func() bool {
			var waiting int64
			err := db.Raw("SELECT COUNT(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting).Error
			return err == nil && waiting > 0
		}, 10*time.Second, 20*time.Millisecond)
		return tx.Exec("SELECT id FROM bills WHERE id = ? FOR UPDATE NOWAIT", bill.ID).Error
	}))
	require.NoError(t, <-visit)
	var visits int64
	require.NoError(t, db.Model(&database.CustomerVisit{}).Where("bill_id = ?", bill.ID).Count(&visits).Error)
	require.EqualValues(t, 1, visits)
}
