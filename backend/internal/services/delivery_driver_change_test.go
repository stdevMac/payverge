package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func seedDriverOnDelivery(t *testing.T, svc *DeliveryService, businessID, deliveryID uint, status database.DeliveryStatus) database.DeliveryDriver {
	t.Helper()
	driver := database.DeliveryDriver{
		BusinessID: businessID, Name: "Dana", Phone: "1", Status: database.DriverStatusBusy,
		IsAvailable: true, IsActive: true, CurrentDeliveryID: &deliveryID,
	}
	require.NoError(t, svc.db.Create(&driver).Error)
	require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", deliveryID).Updates(map[string]interface{}{
		"status": status, "driver_id": driver.ID, "assigned_at": time.Now().UTC(),
	}).Error)
	return driver
}

func TestDriverPerformance_CountsCancelledAndFailedOrders(t *testing.T) {
	for _, status := range []database.DeliveryStatus{database.DeliveryStatusCancelled, database.DeliveryStatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			_, _, delivery := seedDeliveryTriple(t, svc, businessID)
			driver := seedDriverOnDelivery(t, svc, businessID, delivery.ID, database.DeliveryStatusAssigned)

			require.NoError(t, svc.UpdateDeliveryStatus(delivery.ID, status, nil, "staff:1"))

			card, err := svc.GetDriverPerformance(businessID, driver.ID)
			require.NoError(t, err)
			require.Equal(t, 1, card.CancelledCount+card.FailedCount)
			require.Equal(t, status == database.DeliveryStatusFailed, card.FailedCount == 1)
			require.Empty(t, card.ActiveQueue)
			require.NoError(t, svc.db.First(&driver, driver.ID).Error)
			require.Nil(t, driver.CurrentDeliveryID, "the driver is free again")
			require.Equal(t, database.DriverStatusOnline, driver.Status)
		})
	}
}

func seedFreeDriver(t *testing.T, svc *DeliveryService, businessID uint, name string) database.DeliveryDriver {
	t.Helper()
	driver := database.DeliveryDriver{
		BusinessID: businessID, Name: name, Phone: "2", Status: database.DriverStatusOnline, IsAvailable: true, IsActive: true,
	}
	require.NoError(t, svc.db.Create(&driver).Error)
	return driver
}

func TestAssignDriver_ReplacesTheCurrentDriver(t *testing.T) {
	for _, status := range []database.DeliveryStatus{
		database.DeliveryStatusAssigned, database.DeliveryStatusPickedUp,
		database.DeliveryStatusInTransit, database.DeliveryStatusNearby,
	} {
		t.Run(string(status), func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			_, _, delivery := seedDeliveryTriple(t, svc, businessID)
			old := seedDriverOnDelivery(t, svc, businessID, delivery.ID, status)
			next := seedFreeDriver(t, svc, businessID, "Nico")
			assigned := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
			times := map[string]interface{}{"assigned_at": assigned}
			if status != database.DeliveryStatusAssigned {
				times["actual_pickup_time"] = assigned.Add(10 * time.Minute)
			}
			require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).Updates(times).Error)

			require.NoError(t, svc.AssignDriverByBusiness(businessID, delivery.ID, next.ID, &old.ID, "staff:7"))
			// A repeated request changes nothing.
			require.NoError(t, svc.AssignDriverByBusiness(businessID, delivery.ID, next.ID, &old.ID, "staff:7"))

			var row database.DeliveryOrder
			require.NoError(t, svc.db.First(&row, delivery.ID).Error)
			require.Equal(t, next.ID, *row.DriverID)
			require.Equal(t, status, row.Status)
			require.Equal(t, status != database.DeliveryStatusAssigned, row.AssignedAt.Equal(assigned),
				"the times of a picked-up order stay in order")
			var before, after database.DeliveryDriver
			require.NoError(t, svc.db.First(&before, old.ID).Error)
			require.Nil(t, before.CurrentDeliveryID)
			require.Equal(t, database.DriverStatusOnline, before.Status)
			require.NoError(t, svc.db.First(&after, next.ID).Error)
			require.Equal(t, delivery.ID, *after.CurrentDeliveryID)
			require.Equal(t, database.DriverStatusBusy, after.Status)
			var history []database.DeliveryStatusHistory
			require.NoError(t, svc.db.Where("delivery_order_id = ? AND notes LIKE ?", delivery.ID, "Driver %").Find(&history).Error)
			require.Len(t, history, 1)
			require.Equal(t, "Driver changed from Dana to Nico", history[0].Notes)
			require.Equal(t, "staff:7", history[0].ChangedBy)
			require.Equal(t, status, history[0].Status)
		})
	}
}

// Staff can move an order on without a driver and enter who took it later. The
// order goes on as it is, and the guest is not told about a driver again.
func TestAssignDriver_NamesTheDriverOfAnOrderOnItsWay(t *testing.T) {
	for _, status := range []database.DeliveryStatus{
		database.DeliveryStatusPickedUp, database.DeliveryStatusInTransit, database.DeliveryStatusNearby,
	} {
		t.Run(string(status), func(t *testing.T) {
			db := setupHospitalityServiceTestDB(t)
			mail := &mockNotificationDispatcher{}
			svc := NewDeliveryService(db, newTestNotificationManager(mail))
			businessID := createTestHospitalityBusiness(t, db, t.Name()).ID
			_, _, delivery := seedDeliveryTripleWithEmail(t, svc, businessID, 1000)
			driver := seedFreeDriver(t, svc, businessID, "Nico")
			pickedUp := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
			require.NoError(t, db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).
				Updates(map[string]interface{}{"status": status, "actual_pickup_time": pickedUp}).Error)

			require.NoError(t, svc.AssignDriverByBusiness(businessID, delivery.ID, driver.ID, nil, "staff:7"))

			var row database.DeliveryOrder
			require.NoError(t, db.First(&row, delivery.ID).Error)
			require.Equal(t, driver.ID, *row.DriverID)
			require.Equal(t, status, row.Status)
			require.True(t, row.ActualPickupTime.Equal(pickedUp))
			require.NoError(t, db.First(&driver, driver.ID).Error)
			require.Equal(t, delivery.ID, *driver.CurrentDeliveryID)
			require.Equal(t, database.DriverStatusBusy, driver.Status)
			guestTitle, _, _ := localizedGuestMessage(database.DeliveryStatusAssigned, "", LocaleEN)
			for _, sent := range mail.notifications {
				require.NotEqual(t, guestTitle, sent.Title)
			}
		})
	}
}

func TestAssignDriver_RefusesAReplacementThatIsOutOfDate(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	_, _, delivery := seedDeliveryTriple(t, svc, businessID)
	old := seedDriverOnDelivery(t, svc, businessID, delivery.ID, database.DeliveryStatusInTransit)
	next := seedFreeDriver(t, svc, businessID, "Nico")
	busy := seedFreeDriver(t, svc, businessID, "Bea")
	other := delivery.ID + 100
	require.NoError(t, svc.db.Model(&busy).Update("current_delivery_id", other).Error)

	require.ErrorIs(t, svc.AssignDriverByBusiness(businessID, delivery.ID, next.ID, nil, "staff:7"), ErrDeliveryAlreadyAssigned)
	require.ErrorIs(t, svc.AssignDriverByBusiness(businessID, delivery.ID, next.ID, &busy.ID, "staff:7"), ErrDeliveryAlreadyAssigned)
	require.Error(t, svc.AssignDriverByBusiness(businessID, delivery.ID, busy.ID, &old.ID, "staff:7"), "a busy driver cannot take over")
	require.NoError(t, svc.db.First(&old, old.ID).Error)
	require.Equal(t, delivery.ID, *old.CurrentDeliveryID, "a refused change leaves the driver on the order")

	require.NoError(t, svc.UpdateDeliveryStatus(delivery.ID, database.DeliveryStatusDelivered, nil, "staff:7"))
	require.ErrorIs(t, svc.AssignDriverByBusiness(businessID, delivery.ID, next.ID, &old.ID, "staff:7"), ErrDeliveryStatusTerminal)
}

func TestAssignDriver_ReplacingMailsTheGuestNothing(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	mail := &mockNotificationDispatcher{}
	svc := NewDeliveryService(db, newTestNotificationManager(mail))
	business := createTestHospitalityBusiness(t, db, t.Name())
	_, _, delivery := seedDeliveryTripleWithEmail(t, svc, business.ID, 1000)
	old := seedDriverOnDelivery(t, svc, business.ID, delivery.ID, database.DeliveryStatusInTransit)
	next := seedFreeDriver(t, svc, business.ID, "Nico")

	require.NoError(t, svc.AssignDriverByBusiness(business.ID, delivery.ID, next.ID, &old.ID, "staff:7"))
	guestTitle, _, _ := localizedGuestMessage(database.DeliveryStatusAssigned, "", LocaleEN)
	for _, sent := range mail.notifications {
		require.NotEqual(t, guestTitle, sent.Title)
	}
}
