//go:build integration_postgres

package paidreceipt

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// PostgreSQL refuses every statement of a transaction after one failed. The bill
// must be settled, and staff told, when the receipt cannot be stored.
func TestSettlementSurvivesAFailedReceipt_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	database.SetBillPaidWithoutPaymentHook(QueueInSettlement)
	t.Cleanup(func() {
		database.SetBillPaidWithoutPaymentHook(nil)
		database.SetTestDB(previous)
		_ = pg.Terminate(ctx)
	})
	db := pg.DB
	require.NoError(t, database.BootstrapGenesisSchema(db))
	business := &database.Business{Name: "Covered", OwnerAddress: "0xcovered", IsActive: true, DefaultCurrency: "USD"}
	require.NoError(t, db.Create(business).Error)

	settle := func(number string) *database.Bill {
		bill := &database.Bill{BusinessID: business.ID, BillNumber: number, Status: database.BillStatusOpen, Items: "[]"}
		require.NoError(t, db.Create(bill).Error)
		var last database.Order
		for i, items := range []string{
			`[{"id":"a","menu_item_name":"Milanesa","price":100,"quantity":1,"subtotal":100}]`,
			`[{"id":"b","menu_item_name":"Flan","price":5,"quantity":1,"subtotal":5}]`,
		} {
			last = database.Order{BusinessID: business.ID, BillID: bill.ID, OrderNumber: number + string(rune('a'+i)), Status: database.OrderStatusPending, Items: items}
			require.NoError(t, db.Create(&last).Error)
			require.NoError(t, database.UpdateOrderStatus(last.ID, database.OrderStatusApproved, "s", ""))
		}
		require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"paid_amount": 10000, "status": database.BillStatusPartial}).Error)
		require.NoError(t, database.UpdateOrderStatus(last.ID, database.OrderStatusOrderCancelled, "s", "out"))
		requirePaid(t, db, bill)
		return bill
	}
	require.Len(t, receipts(t, db, settle("ok").ID), 1)

	require.NoError(t, db.Exec("ALTER TABLE print_jobs ADD CONSTRAINT no_receipts CHECK (kind <> 'receipt') NOT VALID").Error)
	bill := settle("broken")
	require.Empty(t, receipts(t, db, bill.ID))
	var alert database.OperationalAlert
	require.NoError(t, db.Where("resource_id = ? AND alert_type = ?", bill.ID, database.OperationalAlertTypePrintQueueStale).First(&alert).Error)
}
