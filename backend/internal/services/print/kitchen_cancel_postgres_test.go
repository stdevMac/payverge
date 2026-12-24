package print

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// The ticket insert must wait for a cancel that is still committing and then
// see it. SQLite has no row locks, so only Postgres can show this.
func TestKitchenTicket_PostgresWaitsForAConcurrentCancel(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PostgreSQL kitchen ticket race test in short mode")
	}
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	require.NoError(t, pg.DB.AutoMigrate(&database.Business{}, &database.Table{}, &database.Bill{},
		&database.Order{}, &database.Printer{}, &database.PrintJob{}))
	business := mustCreateBusiness(t, pg.DB)
	bill := mustCreateBill(t, pg.DB, business.ID)
	order := &database.Order{
		BusinessID: business.ID, BillID: bill.ID, OrderNumber: "77", Items: "[" + changeItemA + "]",
		Status: database.OrderStatusApproved,
	}
	require.NoError(t, pg.DB.Create(order).Error)

	cancel := pg.DB.Begin()
	require.NoError(t, cancel.Error)
	defer cancel.Rollback()
	require.NoError(t, cancel.Model(&database.Order{}).Where("id = ?", order.ID).
		Update("status", database.OrderStatusOrderCancelled).Error)

	enqueued := make(chan error, 1)
	go func() {
		_, err := NewService(pg.DB).Enqueue(ctx, EnqueueParams{
			BusinessID: business.ID, Kind: database.PrintJobKindKitchen, SourceType: "order",
			SourceID: order.ID, OrderID: &order.ID, Language: "en",
		})
		enqueued <- err
	}()
	select {
	case err := <-enqueued:
		t.Fatalf("the insert did not wait for the cancel: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	require.NoError(t, cancel.Commit().Error)
	require.ErrorIs(t, <-enqueued, ErrOrderCancelled)

	var jobs int64
	require.NoError(t, pg.DB.Model(&database.PrintJob{}).Count(&jobs).Error)
	require.Zero(t, jobs)
}
