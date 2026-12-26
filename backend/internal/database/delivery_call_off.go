package database

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrBillVoidDeliveryOut is returned when VoidBill is called while the driver
// has the food. It is with the guest or comes back: staff first mark the
// delivery delivered, failed or cancelled.
var ErrBillVoidDeliveryOut = errors.New("the delivery of this bill is on its way; mark it delivered, failed or cancelled before voiding")

// IsOut tells that the driver has the food.
func (s DeliveryStatus) IsOut() bool {
	return s == DeliveryStatusPickedUp || s == DeliveryStatusInTransit || s == DeliveryStatusNearby
}

// ClearClaim ends the claim of a delivery that is being finished: nobody works on
// it any more.
func (d *DeliveryOrder) ClearClaim() {
	d.ClaimedByStaffID = nil
	d.ClaimedByName = ""
	d.ClaimedByRole = ""
	d.ClaimedAt = nil
}

// DeliveryCallOff says how a delivery ends without arriving.
type DeliveryCallOff struct {
	Status DeliveryStatus // cancelled or failed
	Kind   string         // what the history calls it, such as "rejected"
	Reason string
	Actor  string
}

// SaveCalledOffDeliveryTx ends a delivery and frees its driver. The order and
// the bill are up to the caller, who holds the row locks of the bill, the
// delivery and its order.
func SaveCalledOffDeliveryTx(tx *gorm.DB, delivery *DeliveryOrder, off DeliveryCallOff, now time.Time) error {
	now = now.UTC()
	delivery.Status = off.Status
	delivery.CancelledAt = &now
	delivery.CancelledBy = off.Actor
	delivery.CancellationReason = off.Reason
	// The delivery keeps its driver, for the driver's cancelled and failed counts.
	delivery.PaymentExpiresAt = nil
	delivery.ClearClaim()
	if err := tx.Omit(clause.Associations).Save(delivery).Error; err != nil {
		return fmt.Errorf("save called-off delivery: %w", err)
	}
	if delivery.DriverID != nil {
		if err := ReleaseDriverTx(tx, *delivery.DriverID, delivery.ID); err != nil {
			return err
		}
	}
	if err := tx.Create(&DeliveryStatusHistory{
		DeliveryOrderID: delivery.ID, Status: off.Status,
		Notes: fmt.Sprintf("Order %s: %s", off.Kind, off.Reason), ChangedBy: off.Actor,
	}).Error; err != nil {
		return fmt.Errorf("record called-off delivery: %w", err)
	}
	return nil
}

// ReleaseDriverTx puts a driver back online, unless they have another delivery
// by now.
func ReleaseDriverTx(tx *gorm.DB, driverID, deliveryID uint) error {
	if err := tx.Model(&DeliveryDriver{}).
		Where("id = ? AND current_delivery_id = ?", driverID, deliveryID).
		Updates(map[string]interface{}{"status": DriverStatusOnline, "current_delivery_id": nil}).Error; err != nil {
		return fmt.Errorf("release driver: %w", err)
	}
	return nil
}

// liveDeliveries selects the deliveries of a bill that are not over.
func liveDeliveries(tx *gorm.DB, billID uint) *gorm.DB {
	return tx.Model(&DeliveryOrder{}).Where("bill_id = ? AND status NOT IN ?", billID,
		[]DeliveryStatus{DeliveryStatusDelivered, DeliveryStatusCancelled, DeliveryStatusFailed})
}

// billHasLiveDeliveryTx reports whether a delivery of the bill is not over.
func billHasLiveDeliveryTx(tx *gorm.DB, billID uint) (bool, error) {
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&DeliveryOrder{}) {
		return false, nil // focused SQLite tests own only some tables
	}
	var count int64
	if err := liveDeliveries(tx, billID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("look for a delivery of bill %d: %w", billID, err)
	}
	return count > 0, nil
}

// lockLiveDeliveriesTx locks the deliveries of a bill that are not over. The
// caller holds the row lock of the bill and has not locked an order yet.
func lockLiveDeliveriesTx(tx *gorm.DB, billID uint) ([]DeliveryOrder, error) {
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&DeliveryOrder{}) {
		return nil, nil // focused SQLite tests own only some tables
	}
	// Most bills have none, and GORM makes room for 20 of these large rows.
	var ids []uint
	if err := liveDeliveries(tx, billID).Clauses(clause.Locking{Strength: "UPDATE"}).
		Order("id").Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("lock deliveries of bill %d: %w", billID, err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var deliveries []DeliveryOrder
	if err := tx.Order("id").Find(&deliveries, ids).Error; err != nil {
		return nil, fmt.Errorf("load deliveries of bill %d: %w", billID, err)
	}
	return deliveries, nil
}

// deliveryCalledOffPublisher tells the dashboards and the guest about deliveries
// that went with their bill or order. The delivery service imports this package,
// so it registers itself here.
var deliveryCalledOffPublisher func(delivery DeliveryOrder)

// SetDeliveryCalledOffPublisher registers the callback invoked for each delivery
// that was called off together with its bill or order, after the commit. Call it
// during startup; nil removes it.
func SetDeliveryCalledOffPublisher(fn func(delivery DeliveryOrder)) {
	deliveryCalledOffPublisher = fn
}

func notifyDeliveriesCalledOff(deliveries []DeliveryOrder) {
	if deliveryCalledOffPublisher == nil {
		return
	}
	for _, delivery := range deliveries {
		deliveryCalledOffPublisher(delivery)
	}
}

// BillGoesOnWithoutDeliveryTx tells whether the own bill of a delivery that was
// just called off stays open for something else: another delivery, an order that
// the kitchen accepted or, once there is money on the bill, any other order. The
// caller holds the row lock of the bill.
func BillGoesOnWithoutDeliveryTx(tx *gorm.DB, bill *Bill, delivery *DeliveryOrder) (bool, error) {
	if live, err := billHasLiveDeliveryTx(tx, bill.ID); err != nil || live {
		return live, err
	}
	others := tx.Model(&Order{}).Where("bill_id = ?", bill.ID)
	if delivery.OrderID != nil {
		others = others.Where("id <> ?", *delivery.OrderID)
	}
	if bill.PaidAmount > 0 {
		others = others.Where("status <> ?", OrderStatusOrderCancelled)
	} else {
		others = others.Where("status IN ?", KitchenLiveOrderStatuses())
	}
	var count int64
	if err := others.Count(&count).Error; err != nil {
		return false, fmt.Errorf("count other orders of delivery bill: %w", err)
	}
	return count > 0, nil
}

// TakeDeliveryOffBillTx takes what a called-off delivery cost off the bill it
// shares with other orders: its lines, its fee and the driver's tip. The caller
// holds the row lock of the bill, and has saved the delivery and its order.
func TakeDeliveryOffBillTx(tx *gorm.DB, billID uint, delivery *DeliveryOrder, actor string) error {
	var bill Bill
	if err := tx.First(&bill, billID).Error; err != nil {
		return fmt.Errorf("load bill of called-off delivery: %w", err)
	}
	if err := DropDeliveryChargesTx(tx, &bill, delivery, actor); err != nil {
		return err
	}
	return settleLockedBillTx(tx, &bill, changeDeliveryCalledOff)
}
