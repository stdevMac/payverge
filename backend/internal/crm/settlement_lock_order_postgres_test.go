//go:build integration_postgres

package crm

import (
	"context"
	"fmt"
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

// A refund of one bill and new visits of the same guest change one row of the
// customer at the same time. No points may be lost and nothing may deadlock.
func TestRefundsAndVisitsOfOneGuestRunTogether(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	db := pg.DB
	database.SetTestDB(db)

	business := database.Business{BusinessId: "refund-locks", Name: "Locks", OwnerAddress: "0x1", SettlementAddr: "0x2", TippingAddr: "0x3", IsActive: true, CRMEnabled: true}
	require.NoError(t, db.Create(&business).Error)
	require.NoError(t, db.Create(&database.LoyaltyProgram{BusinessID: business.ID, Enabled: true, PointsPerDollar: 1}).Error)
	customer := database.Customer{Email: "refund-locks@example.com", PasswordHash: "x", Name: "Guest", IsActive: true}
	require.NoError(t, db.Create(&customer).Error)
	guest := database.CustomerBusiness{CustomerID: customer.ID, BusinessID: business.ID, LoyaltyPoints: 1000, IsActive: true}
	require.NoError(t, db.Create(&guest).Error)
	const pairs = 8
	paid := func(number string) *database.Bill {
		bill := &database.Bill{BusinessID: business.ID, BillNumber: number, Status: database.BillStatusPaid, Items: "[]", TotalAmount: 1000,
			PaidAmount: 1000, SettlementAddr: "0x2", TippingAddr: "0x3", CRMCustomerID: &customer.ID}
		require.NoError(t, db.Omit("TableID").Create(bill).Error)
		require.NoError(t, db.Create(&database.Payment{BillID: bill.ID, PayerAddr: "guest", Amount: 1000, TxHash: "plugin_" + number,
			Status: database.PaymentStatusConfirmed, PaymentMethod: "plugin"}).Error)
		return bill
	}
	service := NewService(db)
	done := make(chan error, 2*pairs)
	var refunds []string
	var visits []uint
	for i := range pairs {
		old := paid(fmt.Sprintf("OLD-%d", i))
		require.NoError(t, service.RecordBillSettlementVisit(old.ID))
		refunds = append(refunds, "plugin_"+old.BillNumber)
		visits = append(visits, paid(fmt.Sprintf("NEW-%d", i)).ID)
	}
	for i := range pairs {
		go func() { _, err := database.ApplyPluginRefundCumulative(refunds[i], 1000); done <- err }()
		go func() { done <- service.RecordBillSettlementVisit(visits[i]) }()
	}
	for range 2 * pairs {
		require.NoError(t, <-done)
	}
	require.NoError(t, db.First(&guest, guest.ID).Error)
	require.Equal(t, 1000+pairs*10, guest.LoyaltyPoints)
	require.Equal(t, pairs, guest.VisitCount)
	require.InDelta(t, pairs*10, guest.TotalSpent, 0.001)
}
