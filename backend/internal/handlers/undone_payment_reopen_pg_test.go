//go:build integration_postgres

package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// The real unique index allows the reopened bill beside the new one of its
// table, and the lists still say where it was.
func TestUndonePaymentReopensTheBillWithoutItsTable_Postgres(t *testing.T) {
	pg, err := genesisdb.Start(context.Background())
	require.NoError(t, err)
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() {
		database.SetTestDB(previous)
		_ = pg.Terminate(context.Background())
	})
	db := database.GetDB()
	biz := &database.Business{BusinessId: "undo-pg", Name: "Undo", OwnerAddress: "0x00000000000000000000000000000000000000a2"}
	require.NoError(t, db.Create(biz).Error)
	table := &database.Table{BusinessID: biz.ID, Name: "Patio 1", TableCode: "undo-pg", IsActive: true}
	require.NoError(t, db.Create(table).Error)
	closed := time.Now().Add(-time.Hour)
	bill := &database.Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: "B-undo-pg", Status: database.BillStatusPaid,
		Items: "[]", Subtotal: 10000, TotalAmount: 10000, PaidAmount: 10000, ClosedAt: &closed, SettledAt: &closed}
	require.NoError(t, db.Create(bill).Error)
	require.NoError(t, db.Create(&database.Order{BusinessID: biz.ID, BillID: bill.ID, OrderNumber: "O-undo-pg",
		Status: database.OrderStatusInKitchen, Items: "[]"}).Error)
	require.NoError(t, db.Create(&database.Payment{BillID: bill.ID, Amount: 6000, TxHash: "plugin_undo_pg",
		Status: database.PaymentStatusConfirmed, PayerAddr: "guest"}).Error)
	next := &database.Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: "B-next-pg", Status: database.BillStatusOpen, Items: "[]"}
	require.NoError(t, db.Create(next).Error)

	require.NoError(t, database.UndoPluginPayment("plugin_undo_pg"))

	var withoutPlace int64
	require.NoError(t, db.Model(&database.Bill{}).
		Where("id = ? AND status = ? AND table_id IS NULL AND counter_id IS NULL AND closed_at IS NULL", bill.ID, database.BillStatusPartial).
		Count(&withoutPlace).Error)
	require.EqualValues(t, 1, withoutPlace)
	open, _, err := database.GetOpenBillByTableID(table.ID)
	require.NoError(t, err)
	require.Equal(t, next.ID, open.ID)

	orders, err := database.GetOrdersByBusinessIDPaginated(biz.ID, "",
		database.PaginationParams{Page: 1, PageSize: 20}, database.OrderListOptions{ActiveBillsOnly: true})
	require.NoError(t, err)
	require.Len(t, orders.Data, 1)
	require.Equal(t, "Patio 1", orders.Data[0].Bill.CounterName)
}
