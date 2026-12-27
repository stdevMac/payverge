package database

import (
	"fmt"

	"gorm.io/gorm"
)

// ReturnRedeemedPointsTx gives a guest back the points redeemed on a bill that
// ends without being paid, and takes their discount off the bill. The caller
// holds the bill's row lock. Repeating it changes nothing.
func ReturnRedeemedPointsTx(tx *gorm.DB, bill *Bill) error {
	total := bill.TotalAmount + min(bill.LoyaltyDiscountCents, billGrossCents(bill))
	return keepRedeemedPointsTx(tx, bill, 0, 0, total)
}

// ReturnUnusedPointsTx is ReturnRedeemedPointsTx for a bill that ends with
// nothing left to pay. Points that cover food on it, or that were used next to
// a payment, stay spent.
func ReturnUnusedPointsTx(tx *gorm.DB, bill *Bill) error {
	if bill.PaidAmount > 0 || billCoveredByPoints(bill) {
		return nil
	}
	return ReturnRedeemedPointsTx(tx, bill)
}

// billCoveredByPoints reports whether redeemed points pay for all the food on
// the bill.
func billCoveredByPoints(bill *Bill) bool {
	return bill.TotalAmount <= 0 && bill.LoyaltyPointsRedeemed > 0 && billGrossCents(bill) > 0
}

// capRedeemedPointsTx lowers a points discount that became larger than the food
// left on the bill to that food, and gives the guest the rest of the points.
func capRedeemedPointsTx(tx *gorm.DB, bill *Bill) error {
	gross := billGrossCents(bill)
	if bill.LoyaltyDiscountCents <= gross {
		return nil
	}
	// Rounded up, as when the points were redeemed.
	points := (int64(bill.LoyaltyPointsRedeemed)*gross + bill.LoyaltyDiscountCents - 1) / bill.LoyaltyDiscountCents
	return keepRedeemedPointsTx(tx, bill, int(points), gross, bill.TotalAmount)
}

// keepRedeemedPointsTx leaves points and discount on the bill and returns the
// other points to who redeemed them. A redemption that changed since the bill
// was read is left alone.
func keepRedeemedPointsTx(tx *gorm.DB, bill *Bill, points int, discount, total int64) error {
	redeemed, customerID := bill.LoyaltyPointsRedeemed, bill.LoyaltyRedeemedByCustomerID
	if redeemed <= 0 || customerID == nil {
		return nil
	}
	// A refund in full may have given some or all of them back already.
	returned := min(bill.LoyaltyPointsReturned, int64(points))
	giveBack := int64(redeemed) - bill.LoyaltyPointsReturned - (int64(points) - returned)
	left := customerID
	if points == 0 {
		left = nil
	}
	result := tx.Model(&Bill{}).
		Where("id = ? AND loyalty_points_redeemed = ? AND loyalty_redeemed_by_customer_id = ?", bill.ID, redeemed, *customerID).
		Updates(map[string]interface{}{
			"loyalty_points_redeemed":         points,
			"loyalty_points_returned":         returned,
			"loyalty_redeemed_by_customer_id": left,
			"loyalty_discount_cents":          discount,
			"total_amount":                    total,
		})
	if result.Error != nil {
		return fmt.Errorf("failed to update redeemed points of bill: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return nil
	}
	bill.LoyaltyPointsRedeemed, bill.LoyaltyRedeemedByCustomerID = points, left
	bill.LoyaltyPointsReturned = returned
	bill.LoyaltyDiscountCents, bill.TotalAmount = discount, total
	if giveBack <= 0 {
		return nil
	}
	if err := tx.Model(&CustomerBusiness{}).
		Where("customer_id = ? AND business_id = ? AND is_active = ?", *customerID, bill.BusinessID, true).
		Update("loyalty_points", gorm.Expr("loyalty_points + ?", giveBack)).Error; err != nil {
		return fmt.Errorf("failed to return redeemed points: %w", err)
	}
	return nil
}

// billGrossCents is the food with tax and service fee, before the discount.
func billGrossCents(bill *Bill) int64 {
	return max(bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount, 0)
}
