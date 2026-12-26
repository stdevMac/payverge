package database

import (
	"fmt"

	"gorm.io/gorm"
)

// billWaitsForOrderTx tells whether an order waits for approval whose dishes are
// not on the bill yet, other than except. Guest checkout for delivery always
// charges its order, also when it did not link the lines (up to 1.3.1).
func billWaitsForOrderTx(tx *gorm.DB, billID, except uint) (bool, error) {
	// Focused SQLite tests own only some tables.
	if tx.Name() != "postgres" && (!tx.Migrator().HasTable(&Order{}) || !tx.Migrator().HasTable(&BillItem{})) {
		return false, nil
	}
	var waiting int64
	if err := tx.Model(&Order{}).
		Where("bill_id = ? AND status = ? AND id <> ? AND COALESCE(created_by, '') <> ?", billID, OrderStatusPending, except, createdByGuestDelivery).
		Where("NOT EXISTS (SELECT 1 FROM bill_items WHERE bill_items.bill_id = orders.bill_id AND bill_items.order_id = orders.id)").
		Count(&waiting).Error; err != nil {
		return false, fmt.Errorf("look for an order that waits for bill %d: %w", billID, err)
	}
	return waiting > 0, nil
}

// UpdateRefundAlertOfDearerBillTx makes the refund alert right after the total of
// a partly paid bill rose from totalBefore, already saved. Such a bill can hold
// more than its total while an order waits (settleBillTx); what is added to it
// uses up that money. Any other bill costs no query. The caller holds the bill's
// row lock.
func UpdateRefundAlertOfDearerBillTx(tx *gorm.DB, bill *Bill, totalBefore int64) error {
	if bill.Status != BillStatusPartial || bill.PaidAmount-totalBefore <= billPaymentAmountTolerance || bill.TotalAmount == totalBefore {
		return nil
	}
	var ofDelivery []OperationalAlert
	if err := tx.Where("business_id = ? AND alert_type = ? AND status IN ? AND resource_type = ? AND resource_id IN (?)",
		bill.BusinessID, OperationalAlertTypePaymentRefundReview,
		[]OperationalAlertStatus{OperationalAlertStatusOpen, OperationalAlertStatusClaimed}, OperationalAlertResourceTypeDelivery,
		tx.Model(&DeliveryOrder{}).Select("id").Where("bill_id = ?", bill.ID)).
		Find(&ofDelivery).Error; err != nil {
		return fmt.Errorf("failed to load refund alert of delivery: %w", err)
	}
	overpaid := bill.PaidAmount-bill.TotalAmount > billPaymentAmountTolerance
	if !overpaid {
		if err := resolveAlertsTx(tx, ofDelivery, "system:bill", "used for the rest of the bill"); err != nil {
			return err
		}
	}
	// An alert that staff closed by hand does not come back. That of a delivery
	// from a table names no amount, so it is still right.
	if !overpaid || len(ofDelivery) == 0 || bill.AtTableOrCounter() {
		if asked, err := CancelledOrderRefundAsked(tx, bill); err != nil || !asked {
			return err
		}
	}
	return syncCancelledOrderRefundAlertTx(tx, bill, bill.PaidAmount, bill.TotalAmount, false)
}
