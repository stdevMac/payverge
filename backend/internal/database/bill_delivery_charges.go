package database

import (
	"fmt"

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
