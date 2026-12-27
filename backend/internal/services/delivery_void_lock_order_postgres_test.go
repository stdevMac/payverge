//go:build integration_postgres

package services

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Bills are voided at the moment their deliveries are accepted and cancelled,
// their tables are merged and drivers are sent out. Nothing deadlocks, and no delivery ends
// half called off: its order, driver, stock and points always follow.
func TestVoidBesideDeliveryCancelAndMerge_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	service := NewDeliveryService(db, nil)
	for _, item := range v.stock {
		require.NoError(t, db.Create(&database.InventoryRecipe{BusinessID: v.business.ID, InventoryItemID: item.ID, MenuItemID: "soup", MenuItemName: "Soup", QuantityRequired: 1}).Error)
	}
	guest := database.Customer{Name: "G", Email: "g@example.com"}
	require.NoError(t, db.Create(&guest).Error)
	require.NoError(t, db.Create(&database.CustomerBusiness{CustomerID: guest.ID, BusinessID: v.business.ID, IsActive: true}).Error)

	const food, fee, points, rounds = 1000, 500, 10, 60
	addOrder := func(bill *database.Bill, by string) *database.Order {
		order := &database.Order{BillID: bill.ID, BusinessID: v.business.ID, Status: database.OrderStatusPending, CreatedBy: by}
		require.NoError(t, database.CreateOrderTx(db, order, []database.OrderItem{{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: 10, Subtotal: 10}}))
		require.NoError(t, db.Create(&database.BillItem{ID: uuid.NewString(), BillID: bill.ID, OrderID: &order.ID,
			MenuItemID: "soup", Name: "Soup", Quantity: 1, Price: 10, Subtotal: 10}).Error)
		return order
	}
	addDelivery := func(bill *database.Bill, key string) (*database.DeliveryOrder, *database.DeliveryDriver) {
		require.NoError(t, database.CreateBill(bill, []database.BillItem{}))
		order := addOrder(bill, "guest_delivery")
		require.NoError(t, db.Model(bill).Updates(map[string]any{"subtotal": food, "total_amount": food + fee - bill.LoyaltyDiscountCents}).Error)
		driver := &database.DeliveryDriver{BusinessID: v.business.ID, Name: "D", Phone: "1", IsAvailable: true, IsActive: true}
		require.NoError(t, service.CreateDriver(driver))
		delivery := &database.DeliveryOrder{BusinessID: v.business.ID, BillID: bill.ID, OrderID: &order.ID, DeliveryNumber: key,
			DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusAssigned, DriverID: &driver.ID, Priority: database.PriorityNormal,
			DeliveryFee: fee, CustomerName: "G", CustomerPhone: "1", QuoteMetadata: []byte("{}"), CreatedAt: time.Now()}
		require.NoError(t, db.Create(delivery).Error)
		require.NoError(t, db.Model(driver).Updates(map[string]any{"status": database.DriverStatusBusy, "current_delivery_id": delivery.ID}).Error)
		return delivery, driver
	}
	allow := func(err error, allowed ...error) error {
		for _, one := range allowed {
			if errors.Is(err, one) {
				return nil
			}
		}
		return err
	}
	void := func(billID uint) func() error {
		return func() error {
			_, err := database.VoidBill(billID, "owner", "the guest rang")
			return allow(err, database.ErrBillCannotBeVoided, database.ErrBillVoidLiveKitchenTickets)
		}
	}
	cancel := func(deliveryID uint) func() error {
		return func() error { return service.CancelDeliveryOrder(deliveryID, "closed", "staff:1") }
	}

	var voided, merged int
	var accepted atomic.Int64
	for round := range rounds {
		own := func() *database.Bill {
			return &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen,
				LoyaltyDiscountCents: 100, LoyaltyPointsRedeemed: points, LoyaltyRedeemedByCustomerID: &guest.ID}
		}
		source, target := v.table(t), v.table(t)
		atTable, targetBill := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: source.ID},
			&database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: target.ID}
		require.NoError(t, database.CreateBill(targetBill, []database.BillItem{}))
		addOrder(targetBill, "guest")
		require.NoError(t, db.Model(targetBill).Updates(map[string]any{"subtotal": food, "total_amount": food}).Error)
		waiting, cooking := own(), own()
		var deliveries [3]*database.DeliveryOrder
		var drivers [3]*database.DeliveryDriver
		for i, bill := range []*database.Bill{atTable, waiting, cooking} {
			deliveries[i], drivers[i] = addDelivery(bill, fmt.Sprintf("V-%d-%d", round, i))
		}
		require.NoError(t, database.ApproveDeliveryLinkedOrder(*deliveries[2].OrderID, "chef"))

		steps := []func() error{
			void(atTable.ID), cancel(deliveries[0].ID),
			func() error {
				_, _, err := database.MergeTableChecks(database.MergeTablesInput{BusinessID: v.business.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "owner"})
				return allow(err, database.ErrFloorNoActiveBill)
			},
			void(waiting.ID), cancel(deliveries[1].ID),
			void(cooking.ID), cancel(deliveries[2].ID),
			v.guestOrders(v.table(t), fmt.Sprint("beside-void", round)),
			func() error {
				_, err := service.AcceptDeliveryByOrder(v.business.ID, *deliveries[0].OrderID, "staff:2", database.DeliveryPaymentCashOnDelivery)
				if err == nil {
					accepted.Add(1)
				}
				return allow(err, ErrDeliveryInvalidState, database.ErrInvalidStatusTransition)
			},
		}
		if round%2 == 0 { // the void has to call the delivery off by itself
			steps[4] = func() error {
				return allow(service.UpdateDeliveryStatus(deliveries[1].ID, database.DeliveryStatusAssigned, nil, "staff:1"), ErrDeliveryStatusTerminal)
			}
		}
		for i, err := range atOnce(steps...) {
			require.NoError(t, err, "round %d step %d", round, i)
		}

		for i, delivery := range deliveries {
			var got database.DeliveryOrder
			require.NoError(t, db.First(&got, delivery.ID).Error)
			require.Equal(t, database.DeliveryStatusCancelled, got.Status, "round %d delivery %d", round, i)
			var order database.Order
			require.NoError(t, db.First(&order, *delivery.OrderID).Error)
			require.Equal(t, database.OrderStatusOrderCancelled, order.Status, "round %d delivery %d", round, i)
			var driver database.DeliveryDriver
			require.NoError(t, db.First(&driver, drivers[i].ID).Error)
			require.Equal(t, database.DriverStatusOnline, driver.Status)
			require.Nil(t, driver.CurrentDeliveryID)
			var steps int64
			require.NoError(t, db.Model(&database.DeliveryStatusHistory{}).Where("delivery_order_id = ? AND status = ?", delivery.ID, database.DeliveryStatusCancelled).Count(&steps).Error)
			require.EqualValues(t, 1, steps, "called off once")
			var bill database.Bill
			require.NoError(t, db.First(&bill, got.BillID).Error)
			switch {
			case i > 0:
				require.Contains(t, []database.BillStatus{database.BillStatusVoided, database.BillStatusAbandoned}, bill.Status)
			case bill.ID == targetBill.ID:
				merged++
				require.Equal(t, database.BillStatusOpen, bill.Status)
				require.EqualValues(t, food, bill.TotalAmount, "the target's own food")
			default:
				voided++
				require.Contains(t, []database.BillStatus{database.BillStatusVoided, database.BillStatusOpen}, bill.Status)
			}
		}
	}
	t.Logf("table bills: %d merged, %d voided first; %d accepted", merged, voided, accepted.Load())
	var member database.CustomerBusiness
	require.NoError(t, db.Where("customer_id = ?", guest.ID).First(&member).Error)
	require.EqualValues(t, rounds*2*points, member.LoyaltyPoints, "each discount came back once")
	var used, returned int64
	require.NoError(t, db.Model(&database.InventoryMovement{}).Where("movement_type = ?", database.InventoryMovementTypeOrderConsumption).Count(&used).Error)
	require.NoError(t, db.Model(&database.InventoryMovement{}).Where("movement_type = ?", database.InventoryMovementTypeOrderRestoration).Count(&returned).Error)
	require.EqualValues(t, (rounds+int(accepted.Load()))*len(v.stock), returned)
	require.Equal(t, used, returned)
}

// Staff accept a delivery whose dishes are not on the bill yet, on two screens at
// the moment its table is merged. The dishes are charged once, on the bill that
// is left.
func TestDeliveryDishesAreChargedOnceBesideAMerge_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	service := NewDeliveryService(db, nil)
	for round := range 40 {
		source, target := v.table(t), v.table(t)
		bill := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: source.ID}
		targetBill := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, TableID: target.ID}
		require.NoError(t, database.CreateBill(bill, []database.BillItem{}))
		require.NoError(t, database.CreateBill(targetBill, []database.BillItem{}))
		order := &database.Order{BillID: bill.ID, BusinessID: v.business.ID, Status: database.OrderStatusPending, CreatedBy: "staff:1"}
		require.NoError(t, database.CreateExtraOrderTx(db, order, []database.OrderItem{{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: 10, Subtotal: 10}}))
		_, err := service.CreateDeliveryOrder(CreateDeliveryOrderRequest{BusinessID: v.business.ID, BillID: bill.ID, OrderID: &order.ID, CustomerName: "G", CustomerPhone: "1", DeliveryFee: 5})
		require.NoError(t, err)
		accept := func() error {
			_, err := service.AcceptDeliveryByOrder(v.business.ID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
			if errors.Is(err, ErrDeliveryInvalidState) {
				return nil // the other screen was first
			}
			return err
		}
		merge := func() error {
			_, _, err := database.MergeTableChecks(database.MergeTablesInput{BusinessID: v.business.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "owner"})
			return err
		}
		for i, err := range atOnce(accept, accept, merge) {
			require.NoError(t, err, "round %d step %d", round, i)
		}
		require.NoError(t, db.First(order, order.ID).Error)
		require.Equal(t, database.OrderStatusApproved, order.Status)
		require.Equal(t, targetBill.ID, order.BillID)
		var got database.Bill
		require.NoError(t, db.First(&got, targetBill.ID).Error)
		require.EqualValues(t, 1000, got.Subtotal, "round %d", round)
		require.Equal(t, got.Subtotal+got.TaxAmount+got.ServiceFeeAmount+500, got.TotalAmount)
		var lines int64
		require.NoError(t, db.Model(&database.BillItem{}).Where("order_id = ? AND bill_id = ?", order.ID, targetBill.ID).Count(&lines).Error)
		require.EqualValues(t, 1, lines)
	}
}
