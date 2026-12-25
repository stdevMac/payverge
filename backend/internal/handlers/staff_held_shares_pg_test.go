//go:build integration_postgres

package handlers

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// Two people take the last money of a bill at the same moment, while guests
// hold shares of it: it is charged once, and nothing keeps waiting.
func TestStaffTakeHeldSharesOnce_Postgres(t *testing.T) {
	pg, err := genesisdb.Start(context.Background())
	require.NoError(t, err)
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() {
		database.SetTestDB(previous)
		_ = pg.Terminate(context.Background())
	})
	db := database.GetDB()
	biz := &database.Business{BusinessId: "held-pg", Name: "Held", OwnerAddress: "0x00000000000000000000000000000000000000a1"}
	require.NoError(t, db.Create(biz).Error)
	table := &database.Table{BusinessID: biz.ID, Name: "T1", TableCode: "held-pg", IsActive: true}
	require.NoError(t, db.Create(table).Error)
	bill := &database.Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: "B-held-pg", Status: database.BillStatusOpen,
		Items: "[]", Subtotal: 3000, TotalAmount: 3000}
	require.NoError(t, db.Create(bill).Error)
	order := &database.Order{BusinessID: biz.ID, BillID: bill.ID, OrderNumber: "O-held-pg", Status: database.OrderStatusPending, Items: "[]"}
	require.NoError(t, db.Create(order).Error)
	for _, guest := range []string{"g1", "g2"} {
		share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: guest,
			Mode: database.BillSplitModeCustom, AmountCents: 1000, IdempotencyKey: guest, HoldTTL: time.Hour, Now: time.Now().UTC()})
		require.NoError(t, err)
		require.NoError(t, db.Create(&database.AlternativePayment{BillID: bill.ID, Amount: 1000, BillAmountCents: 1000,
			ParticipantAddr: database.BillSplitAlternativePaymentParticipantAddr(share.ID),
			PaymentMethod:   database.PaymentMethodCash, Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC()}).Error)
	}
	state, err := database.GetBillSplitStateByBillID(bill.ID, time.Now().UTC())
	require.NoError(t, err)
	require.Len(t, state.Shares, 2)
	require.NotEqual(t, state.Shares[0].GuestNumber, state.Shares[1].GuestNumber)

	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Go(func() {
			_, _, results[i] = database.CreateConfirmedAlternativePaymentReleasingHolds(&database.AlternativePayment{
				BillID: bill.ID, ParticipantAddr: fmt.Sprintf("staff-%d", i), Amount: 3000, BillAmountCents: 3000,
				PaymentMethod: database.PaymentMethodCash}, nil)
		})
	}
	wg.Wait()
	require.True(t, (results[0] == nil) != (results[1] == nil), "%v", results)

	require.NoError(t, db.First(bill, bill.ID).Error)
	require.EqualValues(t, 3000, bill.PaidAmount)
	require.Equal(t, database.BillStatusPaid, bill.Status)
	var waiting int64
	require.NoError(t, db.Model(&database.AlternativePayment{}).
		Where("bill_id = ? AND status = ?", bill.ID, database.AltPaymentStatusPending).Count(&waiting).Error)
	require.Zero(t, waiting)

	// The order still needs an answer, so it stays in sight and holds the table.
	list, err := database.GetOrdersByBusinessIDPaginated(biz.ID, "pending",
		database.PaginationParams{Page: 1, PageSize: 20}, database.OrderListOptions{ActiveBillsOnly: true})
	require.NoError(t, err)
	require.Len(t, list.Data, 1)
	live, err := database.GetTableLiveService(table.ID)
	require.NoError(t, err)
	require.False(t, live.OpenBill)
	require.EqualValues(t, 1, live.Orders)
}
