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

// OrderHasLiveDeliveryTx reports whether a delivery of the order is not over. The
// caller holds the row lock of the order's bill.
func OrderHasLiveDeliveryTx(tx *gorm.DB, billID, orderID uint) (bool, error) {
	var count int64
	if err := liveDeliveries(tx, billID).Where("order_id = ?", orderID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("look for a delivery of order %d: %w", orderID, err)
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
// just called off stays open for something else that guests owe, paid or not:
// another delivery, any other order that was not cancelled, also one that waits
// for approval or was served, or a dish that staff added by hand. The order of
// another delivery that was called off too is no reason. The caller holds the row
// lock of the bill, and called LinkDeliveryLinesTx before the call-off.
func BillGoesOnWithoutDeliveryTx(tx *gorm.DB, bill *Bill, delivery *DeliveryOrder) (bool, error) {
	if live, err := billHasLiveDeliveryTx(tx, bill.ID); err != nil || live {
		return live, err
	}
	calledOff := tx.Model(&DeliveryOrder{}).Select("order_id").Where("bill_id = ? AND order_id IS NOT NULL AND status IN ?",
		bill.ID, []DeliveryStatus{DeliveryStatusCancelled, DeliveryStatusFailed})
	var count int64
	if err := tx.Model(&Order{}).Where("bill_id = ? AND status <> ? AND id NOT IN (?)", bill.ID, OrderStatusOrderCancelled, calledOff).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("count other orders of delivery bill: %w", err)
	}
	if count > 0 || delivery.OrderID == nil {
		return count > 0, nil // without an order, the lines of no order are the delivery's
	}
	if err := tx.Model(&BillItem{}).Where("bill_id = ? AND order_id IS NULL AND subtotal > 0", bill.ID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("count other dishes of delivery bill: %w", err)
	}
	return count > 0, nil
}

// LinkDeliveryLinesTx gives the order of a delivery the lines that charge it, when
// guest checkout did not (up to 1.3.1). Afterwards the lines of no order are the
// dishes that staff added by hand, and calling off the delivery leaves them. The
// caller holds the row lock of the bill, and the order is not cancelled yet.
func LinkDeliveryLinesTx(tx *gorm.DB, billID uint) error {
	return linkOrdersOfBillTx(tx, billID)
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

// CalledOffDeliveryIsPaid tells that a bill, less the charges of a delivery that
// was called off, holds money for it: more than its new total, or, when it was
// already settled, the fee and driver tip that stay on it.
func CalledOffDeliveryIsPaid(bill *Bill, delivery *DeliveryOrder) bool {
	if bill.PaidAmount <= 0 {
		return false
	}
	settled := bill.Status != BillStatusOpen && bill.Status != BillStatusPartial
	return bill.PaidAmount > bill.TotalAmount || settled && delivery.DeliveryFee+delivery.DriverTip > 0
}

// DeliveryRefundAlert is the alert about guest money on the bill of a delivery
// that ended without arriving; kind says how. It names no amounts: more people
// see alerts than money.
func DeliveryRefundAlert(delivery *DeliveryOrder, bill *Bill, kind string) (title, body string, metadata map[string]any) {
	return "Paid delivery cancelled — refund review needed",
		fmt.Sprintf("Delivery #%s is %s but the guest has paid on bill #%s. Review and refund manually — automatic refunds are never issued.",
			delivery.DeliveryNumber, kind, bill.Label()),
		map[string]any{
			"delivery_id":     delivery.ID,
			"delivery_number": delivery.DeliveryNumber,
			"bill_id":         bill.ID,
			"bill_number":     bill.BillNumber,
			"display_number":  bill.DisplayNumber,
			"reason":          kind,
		}
}

// askDeliveriesRefundTx raises one alert for the deliveries that went with the
// order a guest cancelled, when the bill holds money for them. bill is the bill as
// it was locked, less their charges. The caller has settled it, which raises an
// alert of its own when dishes have to go back too.
func askDeliveriesRefundTx(tx *gorm.DB, deliveries []DeliveryOrder, bill *Bill) error {
	for i := range deliveries {
		if !CalledOffDeliveryIsPaid(bill, &deliveries[i]) {
			continue
		}
		asked, err := CancelledOrderRefundAsked(tx, bill)
		if err != nil {
			return fmt.Errorf("look for the refund alert of a delivery: %w", err)
		}
		if asked {
			return nil
		}
		title, body, metadata := DeliveryRefundAlert(&deliveries[i], bill, string(deliveries[i].Status))
		if err := createAlertForRefundTx(tx, bill.BusinessID, OperationalAlertResourceTypeDelivery, deliveries[i].ID, title, body, metadata); err != nil {
			return err
		}
		// Adds the amount, which is for all of them.
		return SettleBillAfterCancelTx(tx, bill.ID)
	}
	return nil
}
