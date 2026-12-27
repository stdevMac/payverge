package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// BillDeliveryChargesTx returns the delivery fee and driver tip that a bill's
// total carries on top of its lines, tax, service fee and discount. No line
// holds them, so whoever computes the total again must add them back. Call it
// with the bill as stored, before changing its totals or its discount.
//
// A delivery that was cancelled or failed charges nothing. Neither does one
// whose fee is no longer in the total: the venue may have charged it as a line
// since. A bill whose total is just its lines costs no query.
func BillDeliveryChargesTx(tx *gorm.DB, bill *Bill) (int64, error) {
	gross := bill.Subtotal + bill.TaxAmount + bill.ServiceFeeAmount
	extra := bill.TotalAmount - NetBillTotalCents(gross, bill.LoyaltyDiscountCents)
	if bill.ID == 0 || extra <= 0 {
		return 0, nil
	}
	var live int64
	if err := tx.Model(&DeliveryOrder{}).
		Select("COALESCE(SUM(COALESCE(delivery_fee, 0) + COALESCE(driver_tip, 0)), 0)").
		Where("bill_id = ? AND status NOT IN ?", bill.ID, []DeliveryStatus{DeliveryStatusCancelled, DeliveryStatusFailed}).
		Scan(&live).Error; err != nil {
		return 0, fmt.Errorf("failed to load delivery charges of bill: %w", err)
	}
	return min(extra, live), nil
}

// calledOffDeliveryChargesTx returns the delivery fee and driver tip that a
// settled bill still has in its total for deliveries that ended with their
// cancelled order. Those charges are not owed any more. The bill of a delivery
// without an order, or whose dishes went out, says nothing sure: only staff know
// what its guests should get back, so then it returns 0. A bill whose total is
// just its lines costs no query.
func calledOffDeliveryChargesTx(tx *gorm.DB, bill *Bill) (int64, error) {
	extra := bill.TotalAmount - NetBillTotalCents(bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount, bill.LoyaltyDiscountCents)
	if extra <= 0 || !billStatusIsSettled(bill.Status) {
		return 0, nil
	}
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&DeliveryOrder{}) {
		return 0, nil // focused SQLite tests own only some tables
	}
	var charges struct{ CalledOff, Others int64 }
	calledOff := []DeliveryStatus{DeliveryStatusCancelled, DeliveryStatusFailed}
	if err := tx.Model(&DeliveryOrder{}).
		Joins("LEFT JOIN orders ON orders.id = delivery_orders.order_id").
		Select(`COALESCE(SUM(CASE WHEN delivery_orders.status IN ? AND orders.status = ? THEN COALESCE(delivery_fee, 0) + COALESCE(driver_tip, 0) ELSE 0 END), 0) AS called_off,
			COALESCE(SUM(CASE WHEN delivery_orders.status IN ? AND orders.status = ? THEN 0 ELSE COALESCE(delivery_fee, 0) + COALESCE(driver_tip, 0) END), 0) AS others`,
			calledOff, OrderStatusOrderCancelled, calledOff, OrderStatusOrderCancelled).
		Where("delivery_orders.bill_id = ?", bill.ID).
		Scan(&charges).Error; err != nil {
		return 0, fmt.Errorf("failed to load charges of called-off deliveries: %w", err)
	}
	return max(min(extra-charges.Others, charges.CalledOff), 0), nil
}

// CalledOff tells that a delivery was cancelled or failed.
func (d *DeliveryOrder) CalledOff() bool {
	return d.Status == DeliveryStatusCancelled || d.Status == DeliveryStatusFailed
}

// SplitDeliveryCharges returns the delivery fee and driver tip that a bill's
// stored total carries, for documents that list them. deliveries are all those of
// the bill: a merged check can have several. Both are 0 when the total is just the
// bill's lines. A delivery called off before the payment is no longer in the
// total, one called off later still is: live ones come first, called-off ones only
// explain what is left.
func SplitDeliveryCharges(bill *Bill, deliveries []DeliveryOrder) (fee, tip int64) {
	gross := bill.Subtotal + bill.TaxAmount + bill.ServiceFeeAmount
	rest := max(bill.TotalAmount-NetBillTotalCents(gross, bill.LoyaltyDiscountCents), 0)
	for _, calledOff := range []bool{false, true} {
		for i := range deliveries {
			d := &deliveries[i]
			if d.CalledOff() != calledOff {
				continue
			}
			f := min(d.DeliveryFee, rest)
			t := min(d.DriverTip, rest-f)
			fee, tip, rest = fee+f, tip+t, rest-f-t
		}
	}
	return fee, tip
}

// BillDeliveryChargeLines loads what SplitDeliveryCharges needs. A bill whose
// total is just its lines costs no query.
func BillDeliveryChargeLines(db *gorm.DB, bill *Bill) (fee, tip int64, err error) {
	if bill.TotalAmount <= NetBillTotalCents(bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount, bill.LoyaltyDiscountCents) {
		return 0, 0, nil
	}
	var deliveries []DeliveryOrder
	if err := db.Select("id", "status", "delivery_fee", "driver_tip").
		Where("bill_id = ? AND business_id = ?", bill.ID, bill.BusinessID).
		Order("id DESC").Find(&deliveries).Error; err != nil {
		return 0, 0, fmt.Errorf("failed to load deliveries of bill: %w", err)
	}
	fee, tip = SplitDeliveryCharges(bill, deliveries)
	return fee, tip, nil
}

// ApplyBillTotals sets a bill's totals from its new lines: tax, service fee,
// the discount already on it, and the delivery fee and driver tip its total
// carried. bill must still have the totals it is stored with.
func ApplyBillTotals(tx *gorm.DB, bill *Bill, items []BillItem, business *Business) error {
	charges, err := BillDeliveryChargesTx(tx, bill)
	if err != nil {
		return err
	}
	applyBillTotals(bill, items, business)
	bill.TotalAmount += charges
	return nil
}

// DropDeliveryChargesTx takes the fee and driver tip of a delivery off the total
// of the unpaid bill it was charged on. The delivery must already be saved as
// cancelled or failed, and the caller must hold the bill's row lock.
func DropDeliveryChargesTx(tx *gorm.DB, bill *Bill, delivery *DeliveryOrder, actor string) error {
	if bill.Status != BillStatusOpen && bill.Status != BillStatusPartial {
		return nil
	}
	live, err := BillDeliveryChargesTx(tx, bill)
	if err != nil {
		return err
	}
	gross := bill.Subtotal + bill.TaxAmount + bill.ServiceFeeAmount
	extra := bill.TotalAmount - NetBillTotalCents(gross, bill.LoyaltyDiscountCents)
	charged := min(delivery.DeliveryFee+delivery.DriverTip, extra-live)
	if charged <= 0 {
		return nil
	}
	before, now := bill.TotalAmount, time.Now()
	bill.TotalAmount -= charged
	if err := tx.Model(&Bill{}).Where("id = ?", bill.ID).
		Updates(map[string]interface{}{"total_amount": bill.TotalAmount, "updated_at": now}).Error; err != nil {
		return fmt.Errorf("failed to take delivery charges off bill: %w", err)
	}
	return tx.Create(&BillHistoryEvent{
		BillID: bill.ID, BusinessID: bill.BusinessID, EventType: BillHistoryEventBillUpdated,
		Actor: actor, Reason: "Delivery called off",
		Details: map[string]interface{}{
			"source": "delivery_called_off", "delivery_id": delivery.ID,
			"total_before": before, "total_after": bill.TotalAmount,
		},
		CreatedAt: now,
	}).Error
}
