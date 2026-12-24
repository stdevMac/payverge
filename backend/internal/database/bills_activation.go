package database

import "gorm.io/gorm"

// BusinessHasPaidBill reports whether the business has EVER taken a paid bill —
// the activation boundary used by the day-7 no-first-order nudge and the
// setup-status "no orders yet" banner. Single EXISTS probe; add no ORDER BY —
// it must stay O(index probe) on the bills(business_id) index.
func BusinessHasPaidBill(businessID uint) (bool, error) {
	if db == nil {
		return false, gorm.ErrInvalidDB
	}
	var exists bool
	err := db.Raw(
		"SELECT EXISTS(SELECT 1 FROM bills WHERE business_id = ? AND status = ?)",
		businessID, BillStatusPaid,
	).Scan(&exists).Error
	return exists, err
}

// BusinessHasOrder reports whether the business has EVER received an order that
// was not cancelled: the setup card uses it to tick "place a test order", and a
// rejected order leaves nothing to approve or pay. Same single EXISTS probe, on
// the orders(business_id, ...) index; add no ORDER BY.
func BusinessHasOrder(businessID uint) (bool, error) {
	if db == nil {
		return false, gorm.ErrInvalidDB
	}
	var exists bool
	err := db.Raw(
		"SELECT EXISTS(SELECT 1 FROM orders WHERE business_id = ? AND status <> ?)",
		businessID, OrderStatusOrderCancelled,
	).Scan(&exists).Error
	return exists, err
}
