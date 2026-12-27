package services

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

// assignTestDriver gives the delivery a driver who is out for it.
func assignTestDriver(t *testing.T, svc *DeliveryService, delivery *database.DeliveryOrder) database.DeliveryDriver {
	t.Helper()
	driver := database.DeliveryDriver{BusinessID: delivery.BusinessID, Name: "D", Phone: "1", IsAvailable: true, IsActive: true}
	require.NoError(t, svc.CreateDriver(&driver))
	require.NoError(t, svc.db.Model(&driver).Updates(map[string]any{"status": database.DriverStatusBusy, "current_delivery_id": delivery.ID}).Error)
	require.NoError(t, svc.db.Model(delivery).Update("driver_id", driver.ID).Error)
	return driver
}

// A bill is voided with the delivery on it, as long as the food has not left.
func TestVoidingABillCallsOffItsDelivery(t *testing.T) {
	for _, tc := range []struct {
		delivery  database.DeliveryStatus
		order     database.OrderStatus
		wantOrder database.OrderStatus
	}{
		{database.DeliveryStatusPending, database.OrderStatusPending, database.OrderStatusOrderCancelled},
		{database.DeliveryStatusConfirmed, database.OrderStatusPending, database.OrderStatusOrderCancelled},
		{database.DeliveryStatusAssigned, database.OrderStatusPending, database.OrderStatusOrderCancelled},
		{database.DeliveryStatusReady, database.OrderStatusOrderDelivered, database.OrderStatusOrderDelivered}, // bumped, still here
	} {
		t.Run(string(tc.delivery), func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			database.SetDeliveryCalledOffPublisher(svc.DeliveryCalledOffWithBill)
			t.Cleanup(func() { database.SetDeliveryCalledOffPublisher(nil) })
			bill, order, delivery := seedDeliveryTriple(t, svc, businessID)
			driver := assignTestDriver(t, svc, &delivery)
			claimed := time.Now()
			require.NoError(t, svc.db.Model(&delivery).Updates(map[string]any{"status": tc.delivery, "delivery_fee": 500,
				"payment_expires_at": claimed.Add(time.Minute), "claimed_at": claimed, "claimed_by_name": "Ana"}).Error)
			require.NoError(t, svc.db.Model(&order).Update("status", tc.order).Error)
			told, _, stop := events.GetHub().SubscribeWithReplayTopic(businessID, 0, "delivery.cancelled")
			defer stop()

			voided, err := database.VoidBill(bill.ID, "owner", "the guest rang")
			require.NoError(t, err)
			require.Equal(t, database.BillStatusVoided, voided.Status)
			require.Equal(t, bill.TotalAmount, voided.TotalAmount, "the record of what was voided")

			deliveryID, driverID := delivery.ID, driver.ID
			delivery, driver = database.DeliveryOrder{}, database.DeliveryDriver{}
			require.NoError(t, svc.db.First(&delivery, deliveryID).Error)
			require.Equal(t, database.DeliveryStatusCancelled, delivery.Status)
			require.Equal(t, "owner", delivery.CancelledBy)
			require.NotNil(t, delivery.CancelledAt)
			require.Empty(t, GuestCancellationReason(delivery.CancellationReason), "a machine word")
			require.Nil(t, delivery.PaymentExpiresAt)
			require.Nil(t, delivery.ClaimedAt)
			require.NoError(t, svc.db.First(&order, order.ID).Error)
			require.Equal(t, tc.wantOrder, order.Status)
			require.NoError(t, svc.db.First(&driver, driverID).Error)
			require.Equal(t, database.DriverStatusOnline, driver.Status)
			require.Nil(t, driver.CurrentDeliveryID)
			var steps []database.DeliveryStatusHistory
			require.NoError(t, svc.db.Where("delivery_order_id = ?", delivery.ID).Find(&steps).Error)
			require.Len(t, steps, 1)
			require.Equal(t, database.DeliveryStatusCancelled, steps[0].Status)
			select {
			case <-told:
			case <-time.After(time.Second):
				t.Fatal("the dashboard was not told")
			}
		})
	}
}

// Food that is with the driver has to come back or arrive first. A delivered
// bill can be voided, as that of a table that ate, and stays delivered.
func TestVoidingABillWhoseDeliveryLeft(t *testing.T) {
	for _, status := range []database.DeliveryStatus{database.DeliveryStatusPickedUp, database.DeliveryStatusInTransit,
		database.DeliveryStatusNearby, database.DeliveryStatusDelivered} {
		svc, businessID := newDeliveryTestService(t)
		bill, order, delivery := seedDeliveryTriple(t, svc, businessID)
		require.NoError(t, svc.db.Model(&delivery).Update("status", status).Error)
		require.NoError(t, svc.db.Model(&order).Update("status", database.OrderStatusOrderDelivered).Error)
		_, err := database.VoidBill(bill.ID, "owner", "the guest rang")
		wantBill := database.BillStatusVoided
		if status != database.DeliveryStatusDelivered {
			require.ErrorIs(t, err, database.ErrBillVoidDeliveryOut)
			wantBill = database.BillStatusOpen
		} else {
			require.NoError(t, err)
		}
		require.Equal(t, wantBill, loadTestBill(t, svc.db, bill.ID).Status)
		require.NoError(t, svc.db.First(&delivery, delivery.ID).Error)
		require.Equal(t, status, delivery.Status)
	}
}

func TestVoidingABillWithADeliveryIsAllOrNothing(t *testing.T) {
	errBroken := errors.New("disk is full")
	svc, businessID := newDeliveryTestService(t)
	bill, order, delivery := seedDeliveryTriple(t, svc, businessID)
	driver := assignTestDriver(t, svc, &delivery)
	require.NoError(t, svc.db.Callback().Update().Before("gorm:update").Register("test:broken", func(tx *gorm.DB) {
		if tx.Statement.Table == "delivery_drivers" {
			_ = tx.AddError(errBroken)
		}
	}))
	_, err := database.VoidBill(bill.ID, "owner", "the guest rang")
	require.ErrorIs(t, err, errBroken)
	require.Equal(t, database.BillStatusOpen, loadTestBill(t, svc.db, bill.ID).Status)
	require.NoError(t, svc.db.First(&delivery, delivery.ID).Error)
	require.Equal(t, database.DeliveryStatusPending, delivery.Status)
	require.NoError(t, svc.db.First(&order, order.ID).Error)
	require.Equal(t, database.OrderStatusPending, order.Status)
	require.NoError(t, svc.db.First(&driver, driver.ID).Error)
	require.Equal(t, database.DriverStatusBusy, driver.Status)
}

// Closing a bill that owes nothing cancels the orders that still wait, and so
// their delivery. One that the kitchen finished goes on: it is paid.
func TestClosingABillCallsOffTheDeliveryOfACancelledOrder(t *testing.T) {
	for order, want := range map[database.OrderStatus]database.DeliveryStatus{
		database.OrderStatusPending:        database.DeliveryStatusCancelled,
		database.OrderStatusOrderDelivered: database.DeliveryStatusPending,
	} {
		svc, businessID := newDeliveryTestService(t)
		bill, ordered, delivery := seedDeliveryTriple(t, svc, businessID)
		require.NoError(t, svc.db.Model(&bill).Updates(map[string]any{"subtotal": 0, "total_amount": 0}).Error)
		require.NoError(t, svc.db.Model(&ordered).Update("status", order).Error)
		require.NoError(t, database.CloseBill(bill.ID))
		require.NoError(t, svc.db.First(&delivery, delivery.ID).Error)
		require.Equal(t, want, delivery.Status)
	}
}

// A guest cancels the order of a table that staff meant to send out.
func TestGuestCancelsTheOrderOfADelivery(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	s := newSharedDeliveryBillIn(t, svc, businessID, true, 0)
	require.NoError(t, svc.db.Model(&s.bill).Update("table_id", 7).Error)
	require.NoError(t, svc.db.Model(&database.Order{}).Where("id = ?", *s.delivery.OrderID).Update("created_by", "guest").Error)
	driver := assignTestDriver(t, svc, &s.delivery)
	var order database.Order
	require.NoError(t, svc.db.First(&order, *s.delivery.OrderID).Error)
	done, err := database.CancelPendingGuestOrder(&order, "changed my mind", time.Now())
	require.NoError(t, err)
	require.True(t, done)
	require.NoError(t, svc.db.First(&s.delivery, s.delivery.ID).Error)
	require.Equal(t, database.DeliveryStatusCancelled, s.delivery.Status)
	require.Equal(t, "guest", s.delivery.CancelledBy)
	require.NoError(t, svc.db.First(&driver, driver.ID).Error)
	require.Equal(t, database.DriverStatusOnline, driver.Status)
	require.Equal(t, s.withoutDelivery(t, 0).TotalAmount, loadTestBill(t, svc.db, s.bill.ID).TotalAmount)
}

// A check without food or money still has a delivery on it: the table is not
// free to clear.
func TestClearingATableWithALiveDelivery(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	table := database.Table{BusinessID: businessID, Name: "T1", TableCode: "T1", Capacity: 2, IsActive: true}
	require.NoError(t, svc.db.Create(&table).Error)
	bill := database.Bill{BusinessID: businessID, TableID: table.ID, BillNumber: "B-C-1", Status: database.BillStatusOpen, Items: "[]"}
	require.NoError(t, svc.db.Create(&bill).Error)
	delivery := database.DeliveryOrder{BusinessID: businessID, BillID: bill.ID, DeliveryNumber: "DEL-C1", DeliveryType: database.DeliveryTypeInHouse,
		Status: database.DeliveryStatusPending, CustomerName: "g", CustomerPhone: "1"}
	require.NoError(t, svc.db.Create(&delivery).Error)
	input := database.ClearTableInput{BusinessID: businessID, TableID: table.ID, Actor: "owner"}
	_, err := database.ClearTable(input)
	require.ErrorIs(t, err, database.ErrFloorSettleRequired)
	require.NoError(t, svc.CancelDeliveryOrder(delivery.ID, "closed", "owner"))
	_, err = database.ClearTable(input)
	require.NoError(t, err)
}
