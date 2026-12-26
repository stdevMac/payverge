package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// voidBillEmptiedByCancelTx frees the table when a guest's cancelled order was
// all there ever was on its bill. Guest checkout opened that bill by itself, so
// without this a cancelled test order leaves a $0 check and an occupied table
// that only staff can clear. It voids the bill, as ClearTable does: "closed"
// would stamp a settlement that never happened.
//
// The bill stays when anything else ties it to the table: another order that is
// not cancelled, a line, money or any trace of a payment (a lapsed checkout can
// still be paid), or staff who opened the check or seated a reservation, because
// then guests may sit there and order next.
//
// A counter is not a table: nobody sits there, one takeaway order opens its bill
// and the counter takes no other customer until that bill is gone. So its bill
// also goes when staff opened it, once all its orders are cancelled.
//
// The caller must hold the bill's row lock, have saved the order as cancelled
// and have settled the bill in the same transaction.
func voidBillEmptiedByCancelTx(tx *gorm.DB, order *Order, actor string) error {
	if order.BillID == 0 {
		return nil
	}
	var bill Bill
	if err := tx.First(&bill, order.BillID).Error; err != nil {
		return fmt.Errorf("failed to load bill of cancelled order: %w", err)
	}
	if !bill.AtTableOrCounter() {
		return closeBillOutlivingDeliveryTx(tx, &bill)
	}
	atCounter := bill.TableID == 0 && bill.CounterID != nil
	if !atCounter && (order.CreatedBy != "guest" || bill.TableID == 0 || bill.CounterID != nil || bill.CreatedByStaffID != nil) {
		return nil
	}
	if bill.Status != BillStatusOpen ||
		bill.TotalAmount != 0 || bill.PaidAmount != 0 || bill.TipAmount != 0 || bill.SettledAt != nil ||
		bill.LoyaltyDiscountCents != 0 || bill.LoyaltyPointsRedeemed != 0 {
		return nil
	}
	lines, err := allBillLinesTx(tx, &bill)
	if err != nil || len(lines) > 0 {
		return err
	}
	now := time.Now()
	inUse, err := emptyBillIsInUseTx(tx, bill.ID, atCounter, now)
	if err != nil || inUse {
		return err
	}
	seated, err := reservationSeatedOnBillTx(tx, &bill)
	if err != nil || seated {
		return err
	}

	if err := updateBillLifecycleTx(tx, bill.ID, map[string]interface{}{
		"status": BillStatusVoided, "closed_at": now, "updated_at": now,
	}); err != nil {
		return fmt.Errorf("failed to void bill emptied by a cancelled order: %w", err)
	}
	return createBillHistoryEventsTx(tx, &bill, []BillHistoryEvent{{
		BillID:     bill.ID,
		BusinessID: bill.BusinessID,
		EventType:  BillHistoryEventBillVoided,
		Actor:      actor,
		Details: map[string]interface{}{
			"source": "order_cancelled", "order_id": order.ID, "table_id": bill.TableID, "counter_id": bill.CounterID,
		},
	}})
}

// closeBillOutlivingDeliveryTx ends the own bill of a called-off delivery once the
// last order it went on for is cancelled and nothing is owed or paid, as calling
// off the delivery does with a bill that has nothing else on it.
func closeBillOutlivingDeliveryTx(tx *gorm.DB, bill *Bill) error {
	if bill.Status != BillStatusOpen || bill.TotalAmount != 0 || bill.PaidAmount != 0 ||
		tx.Name() != "postgres" && !tx.Migrator().HasTable(&DeliveryOrder{}) { // focused SQLite tests own only some tables
		return nil
	}
	calledOff := make([]DeliveryOrder, 0, 1) // or gorm makes room for 20
	if err := tx.Select("id", "order_id").
		Where("bill_id = ? AND status IN ?", bill.ID, []DeliveryStatus{DeliveryStatusCancelled, DeliveryStatusFailed}).
		Order("id DESC").Limit(1).Find(&calledOff).Error; err != nil {
		return fmt.Errorf("look for a called-off delivery of bill %d: %w", bill.ID, err)
	}
	if len(calledOff) == 0 {
		return nil
	}
	if goesOn, err := BillGoesOnWithoutDeliveryTx(tx, bill, &calledOff[0]); err != nil || goesOn {
		return err
	}
	return CloseBillTx(tx, bill.ID)
}

// emptyBillIsInUseTx reports whether an open bill with no lines and no money
// still has an order or a payment in any state. Unless it is at a counter, staff
// having opened it or ordered on it counts too.
func emptyBillIsInUseTx(tx *gorm.DB, billID uint, atCounter bool, now time.Time) (bool, error) {
	checks := []struct {
		model interface{}
		where string
		args  []interface{}
	}{
		{&Order{}, "bill_id = ? AND (status <> ? OR (created_by <> 'guest' AND NOT ?))", []interface{}{billID, OrderStatusOrderCancelled, atCounter}},
		{&BillHistoryEvent{}, "bill_id = ? AND event_type = ? AND NOT ?", []interface{}{billID, BillHistoryEventBillCreated, atCounter}},
		{&Payment{}, "bill_id = ?", []interface{}{billID}},
		{&AlternativePayment{}, "bill_id = ?", []interface{}{billID}},
		{&BillSplitShare{}, "bill_id = ? AND status IN ?", []interface{}{billID,
			[]BillSplitShareStatus{BillSplitShareStatusHeld, BillSplitShareStatusSettled}}},
	}
	for _, check := range checks {
		// Focused SQLite tests own only some of these tables.
		if tx.Name() != "postgres" && !tx.Migrator().HasTable(check.model) {
			continue
		}
		var count int64
		if err := tx.Model(check.model).Where(check.where, check.args...).Count(&count).Error; err != nil {
			return false, fmt.Errorf("failed to check whether an empty bill is in use: %w", err)
		}
		if count > 0 {
			return true, nil
		}
	}
	if live, err := billHasLiveDeliveryTx(tx, billID); err != nil || live {
		return live, err
	}
	return BillAwaitsCryptoTransfer(tx, billID, now)
}

// reservationSeatedOnBillTx reports whether a host seated a reservation at the
// bill's table while the bill was open, or right before it: seating opens the
// bill. An older one says nothing, because nobody has to complete it.
func reservationSeatedOnBillTx(tx *gorm.DB, bill *Bill) (bool, error) {
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&TableReservation{}) {
		return false, nil
	}
	var seated []time.Time
	if err := tx.Model(&TableReservation{}).
		Where("business_id = ? AND table_id = ? AND status = ? AND seated_at IS NOT NULL", bill.BusinessID, bill.TableID, "seated").
		Order("seated_at DESC").Limit(1).Pluck("seated_at", &seated).Error; err != nil {
		return false, fmt.Errorf("failed to check for a seated reservation: %w", err)
	}
	return len(seated) > 0 && seated[0].After(bill.CreatedAt.Add(-time.Minute)), nil
}
