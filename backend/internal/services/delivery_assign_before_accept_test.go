package services

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Assigning a driver to an order nobody accepted used to move the delivery to
// "assigned" while the linked order stayed pending, and Accept then refused it.
func TestAssignDriverRejectsUnacceptedLinkedOrder(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	_, order, delivery := seedDeliveryTriple(t, svc, businessID)
	driver := database.DeliveryDriver{BusinessID: businessID, Name: "Driver", Phone: "1", IsAvailable: true, IsActive: true}
	require.NoError(t, svc.db.Create(&driver).Error)

	require.ErrorIs(t, svc.AssignDriver(delivery.ID, driver.ID), ErrInvalidDeliveryTransition)
	var row database.DeliveryOrder
	require.NoError(t, svc.db.First(&row, delivery.ID).Error)
	require.Equal(t, database.DeliveryStatusPending, row.Status)
	require.Nil(t, row.DriverID)

	_, err := svc.AcceptDeliveryByOrder(businessID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.NoError(t, err)
	require.NoError(t, svc.AssignDriver(delivery.ID, driver.ID), "an accepted order can be assigned")
}

// Rows stuck by the old behavior must be recoverable from the Bills queue.
func TestAcceptRecoversDeliveryAssignedBeforeAcceptance(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	_, order, delivery := seedDeliveryTriple(t, svc, businessID)
	require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).
		Update("status", database.DeliveryStatusAssigned).Error)

	res, err := svc.AcceptDeliveryByOrder(businessID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.NoError(t, err)
	require.False(t, res.AwaitingPayment)

	var o database.Order
	require.NoError(t, svc.db.First(&o, order.ID).Error)
	require.Equal(t, database.OrderStatusApproved, o.Status)
	var d database.DeliveryOrder
	require.NoError(t, svc.db.First(&d, delivery.ID).Error)
	require.Equal(t, database.DeliveryStatusAssigned, d.Status, "the driver assignment is kept")

	_, err = svc.AcceptDeliveryByOrder(businessID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.ErrorIs(t, err, ErrDeliveryInvalidState, "a second accept is refused")
}
