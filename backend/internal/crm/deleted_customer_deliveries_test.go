package crm

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestScrubDeletedCustomerDeliveries(t *testing.T) {
	db, svc := setupDeleteAccountDB(t)
	now := time.Now().UTC()
	deleted := &database.Customer{Email: "ada@example.com", IsActive: true}
	active := &database.Customer{Email: "bob@example.com", IsActive: true}
	require.NoError(t, db.Create(deleted).Error)
	require.NoError(t, db.Create(active).Error)

	create := func(customerID uint, number string, status database.DeliveryStatus) *database.DeliveryOrder {
		order := newDeleteAccountDelivery(1, 1, &customerID, number, status)
		require.NoError(t, db.Create(order).Error)
		return order
	}
	touch := func(order *database.DeliveryOrder, status database.DeliveryStatus, at time.Time) {
		require.NoError(t, db.Model(&database.DeliveryOrder{}).Where("id = ?", order.ID).
			UpdateColumns(map[string]any{"status": status, "updated_at": at}).Error)
	}
	finished := create(deleted.ID, "D-FINISHED", database.DeliveryStatusInTransit)
	justFinished := create(deleted.ID, "D-JUST", database.DeliveryStatusInTransit)
	enRoute := create(deleted.ID, "D-LIVE", database.DeliveryStatusInTransit)
	abandoned := create(deleted.ID, "D-OLD", database.DeliveryStatusInTransit)
	other := create(active.ID, "D-OTHER", database.DeliveryStatusDelivered)
	history := &database.DeliveryStatusHistory{
		DeliveryOrderID: finished.ID, Status: database.DeliveryStatusDelivered,
		Location: &database.Location{Latitude: 51.5, Longitude: -0.1, Timestamp: &now}, Notes: "left at apt 2",
	}
	require.NoError(t, db.Create(history).Error)

	require.NoError(t, svc.DeleteCustomerAccount(deleted.ID))
	assertDeliveryUntouched(t, db, finished.ID, deleted.ID)

	touch(finished, database.DeliveryStatusDelivered, now.Add(-2*time.Hour))
	touch(justFinished, database.DeliveryStatusDelivered, now)
	touch(enRoute, database.DeliveryStatusInTransit, now.Add(-2*time.Hour))
	touch(abandoned, database.DeliveryStatusInTransit, now.Add(-31*24*time.Hour))
	touch(other, database.DeliveryStatusDelivered, now.Add(-60*24*time.Hour))

	total := 0
	for i := 0; i < 5; i++ { // one order per batch
		n, err := ScrubDeletedCustomerDeliveries(context.Background(), db, now, 1)
		require.NoError(t, err)
		total += n
	}
	require.Equal(t, 2, total)
	assertDeliveryAnonymized(t, db, finished.ID)
	assertDeliveryAnonymized(t, db, abandoned.ID)
	assertStatusHistoryScrubbed(t, db, history.ID)
	assertDeliveryUntouched(t, db, justFinished.ID, deleted.ID)
	assertDeliveryUntouched(t, db, enRoute.ID, deleted.ID)
	assertDeliveryUntouched(t, db, other.ID, active.ID)
}
