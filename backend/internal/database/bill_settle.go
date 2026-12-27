package database

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// This file decides what a bill looks like once money or orders on it changed.
// Every refund, dispute, reinstatement and cancelled order goes through
// settleBillTx, which looks only at the bill as it is now: its lines, which of
// its orders are cancelled, and how much is collected. What is owed, the alert
// and any debt do not depend on what happened first. The lines and total shown
// while money is owed back do: cancelled lines that already left with an earlier
// refund do not return.
//
//   - owed is the bill without the lines of its cancelled orders.
//   - The cancelled lines leave the bill, unless what is collected still covers
//     the bill with them and is more than owed: then the bill stays as the
//     guest paid it, for receipts and invoices, until money goes back. A bill
//     that stays partly paid because an order waits is not finished, so they
//     leave it: what is added next would be charged on top of them.
//   - One alert asks to refund what is collected above owed. It is resolved
//     when nothing is.
//   - A settled bill stays settled, whoever sends the money back: its guests
//     have left, and an open bill would take the orders of the next ones. Only a
//     payment that is undone as never made reopens it, without its table or
//     counter when that already has a new bill.
//   - A partly paid bill whose total fell to what is collected is paid, unless an
//     order that it does not charge yet still waits: a paid bill takes no more
//     dishes. It is paid once that order is accepted or rejected.
//   - An abandoned bill keeps its lines and total. Without money on it, it stays
//     abandoned.

// billChange says what happened to a bill. It never decides what is owed.
type billChange int

const (
	// changeRefund: money went back, or came back after a dispute.
	changeRefund billChange = iota
	// changeOrderCancelled: one of the bill's orders was cancelled.
	changeOrderCancelled
	// changePaymentUndone: a payment recorded a moment ago should not have
	// counted. It reopens the bill that the payment had settled.
	changePaymentUndone
	// changeDeliveryCalledOff: the bill of a delivery goes on for its other
	// orders, without the delivery.
	changeDeliveryCalledOff
)

// settleBillTx returns the columns to write to a bill, other than paid_amount
// and tip_amount, once newPaid is collected on it, and the status it then has.
// It takes cancelled lines off bill_items and brings the refund alert up to
// date itself. bill gets the new items and totals; its status and paid amount
// stay as they were, for the caller's history event.
//
// The caller must hold the bill's row lock and have loaded the whole row.
func settleBillTx(tx *gorm.DB, bill *Bill, newPaid int64, change billChange) (map[string]interface{}, BillStatus, error) {
	updates := map[string]interface{}{}
	if bill.Status == BillStatusVoided {
		return updates, bill.Status, nil
	}
	if bill.Status == BillStatusAbandoned {
		if max(bill.PaidAmount, newPaid) <= billPaymentAmountTolerance {
			return updates, bill.Status, nil
		}
	} else {
		if err := settleCancelledOrdersTx(tx, bill, newPaid, change, updates); err != nil {
			return nil, "", err
		}
	}
	status := settledBillStatus(bill, newPaid, change)
	if status == BillStatusPaid && newPaid > billPaymentAmountTolerance && (bill.Status == BillStatusOpen || bill.Status == BillStatusPartial) {
		waits, err := billWaitsForOrderTx(tx, bill.ID, 0)
		if err != nil {
			return nil, "", err
		}
		if waits {
			status = BillStatusPartial
		}
	}
	status, err := reopenBesideNewBillTx(tx, bill, status, bill.TotalAmount-newPaid, updates)
	if err != nil {
		return nil, "", err
	}
	if status != bill.Status {
		updates["status"] = status
		if status == BillStatusPaid {
			updates["closed_at"] = time.Now()
		} else {
			updates["closed_at"] = nil
			updates["closed_by_staff_id"] = nil
		}
	}
	return updates, status, nil
}

// saveSettledBillTx writes the updates of settleBillTx, and the caller's own, to
// a bill. A bill that became paid this way, without a payment in this step, gets
// the rest of what a payment does for it. When paid_amount changes, its guests'
// loyalty follows.
func saveSettledBillTx(tx *gorm.DB, bill *Bill, updates map[string]interface{}, status BillStatus) error {
	if err := updateBillLifecycleTx(tx, bill.ID, updates); err != nil {
		return err
	}
	if status == BillStatusPaid && !billStatusIsSettled(bill.Status) {
		if err := finishBillPaidWithoutPaymentTx(tx, bill.ID); err != nil {
			return err
		}
	}
	if paid, changed := updates["paid_amount"].(int64); changed {
		return SyncBillLoyaltyTx(tx, bill, bill.PaidAmount, paid, status)
	}
	return nil
}

// finishBillPaidWithoutPaymentTx runs the paid steps for a bill that was just
// saved as paid because its total fell to what is collected.
func finishBillPaidWithoutPaymentTx(tx *gorm.DB, billID uint) error {
	var paid Bill
	if err := tx.First(&paid, billID).Error; err != nil {
		return fmt.Errorf("failed to load paid bill: %w", err)
	}
	return FinalizeDirectBillPaidTransitionTx(tx, &paid, time.Time{})
}

// SettleCoveredBillTx makes a partly paid bill paid when its new total, already
// saved, is covered by what is collected, and no order waits to go on it. The
// caller holds the bill's row lock.
func SettleCoveredBillTx(tx *gorm.DB, bill *Bill) error {
	if bill.Status != BillStatusPartial || bill.PaidAmount < bill.TotalAmount-billPaymentAmountTolerance {
		return nil
	}
	if waits, err := billWaitsForOrderTx(tx, bill.ID, 0); err != nil {
		return err
	} else if waits {
		if asked, err := CancelledOrderRefundAsked(tx, bill); err != nil || asked {
			return err
		}
		return alertOverpaidBillTx(tx, bill)
	}
	updates := map[string]interface{}{"status": BillStatusPaid, "closed_at": time.Now()}
	if err := saveSettledBillTx(tx, bill, updates, BillStatusPaid); err != nil {
		return fmt.Errorf("failed to settle covered bill: %w", err)
	}
	if err := alertOverpaidBillTx(tx, bill); err != nil {
		return err
	}
	var paid Bill
	if err := tx.First(&paid, bill.ID).Error; err != nil {
		return fmt.Errorf("failed to reload settled bill: %w", err)
	}
	*bill = paid
	return nil
}

// SettleBillAfterCancel settles a bill after its delivery was cancelled or
// failed, or was paid after that. Repeating it changes nothing.
func SettleBillAfterCancel(billID uint) error {
	return db.Transaction(func(tx *gorm.DB) error { return SettleBillAfterCancelTx(tx, billID) })
}

// SettleBillAfterCancelTx settles a bill after one of its orders was cancelled.
// The order must already be saved as cancelled. A bill that never charged the
// order is not written.
func SettleBillAfterCancelTx(tx *gorm.DB, billID uint) error {
	var bill Bill
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, billID).Error; err != nil {
		return fmt.Errorf("failed to load bill of cancelled order: %w", err)
	}
	return settleLockedBillTx(tx, &bill, changeOrderCancelled)
}

func settleLockedBillTx(tx *gorm.DB, bill *Bill, change billChange) error {
	updates, status, err := settleBillTx(tx, bill, bill.PaidAmount, change)
	if err != nil || len(updates) == 0 {
		return err
	}
	updates["updated_at"] = time.Now()
	if err := saveSettledBillTx(tx, bill, updates, status); err != nil {
		return fmt.Errorf("failed to update bill after cancelling an order: %w", err)
	}
	return nil
}

// settledBillStatus returns the status of a bill that holds newPaid.
func settledBillStatus(bill *Bill, newPaid int64, change billChange) BillStatus {
	settled := billStatusIsSettled(bill.Status)
	collected := newPaid > billPaymentAmountTolerance
	status := BillStatusOpen
	switch {
	// Only a bill that was settled before is paid with nothing collected: an
	// open one that owes nothing is a table that has not ordered.
	case newPaid >= bill.TotalAmount-billPaymentAmountTolerance && (collected || settled || bill.SettledAt != nil):
		status = BillStatusPaid
	case collected:
		status = BillStatusPartial
	}
	if settled && (change != changePaymentUndone || bill.Status != BillStatusPaid) {
		return bill.Status
	}
	return status
}

// settleCancelledOrdersTx applies the rules above for the lines of cancelled
// orders and for the alert that asks for their refund.
func settleCancelledOrdersTx(tx *gorm.DB, bill *Bill, newPaid int64, change billChange, updates map[string]interface{}) error {
	owed, cancelled, charges, changed, err := billWithoutCancelledTx(tx, bill, newPaid, change)
	if err != nil {
		return err
	}
	if len(cancelled) == 0 && !changed {
		if bill.PaidAmount <= 0 || newPaid > 0 {
			return nil
		}
		// Focused SQLite tests own only some tables.
		if tx.Name() != "postgres" && (!tx.Migrator().HasTable(&OperationalAlert{}) || !tx.Migrator().HasTable(&DeliveryOrder{})) {
			return nil
		}
		// Everything went back, also what was asked for a delivery whose dishes
		// were never on the bill.
		return syncCancelledOrderRefundAlertTx(tx, bill, newPaid, bill.TotalAmount, false)
	}
	overpaid := newPaid - owed.TotalAmount
	asPaid := changed && newPaid >= bill.TotalAmount && overpaid > billPaymentAmountTolerance
	if asPaid && !billStatusIsSettled(bill.Status) {
		waits, err := billWaitsForOrderTx(tx, bill.ID, 0)
		if err != nil {
			return err
		}
		asPaid = !waits
	}
	if changed && !asPaid {
		if len(cancelled) > 0 {
			if err := tx.Where("bill_id = ? AND COALESCE(order_id, 0) IN ?", bill.ID, cancelled).Delete(&BillItem{}).Error; err != nil {
				return fmt.Errorf("failed to remove cancelled order items: %w", err)
			}
		}
		*bill = owed
		if err := capRedeemedPointsTx(tx, bill); err != nil {
			return err
		}
		updates["subtotal"] = owed.Subtotal
		updates["tax_amount"] = owed.TaxAmount
		updates["service_fee_amount"] = owed.ServiceFeeAmount
		updates["total_amount"] = owed.TotalAmount
		updates["items"] = owed.Items
	}
	if max(bill.PaidAmount, newPaid) <= 0 {
		return nil // nothing was collected, so no refund was asked for
	}
	if asPaid && charges > 0 {
		// Whoever calls off a delivery raises the alert about its charges. One that
		// staff closed by hand does not come back.
		var active int64
		if err := activeRefundAlertsOfBill(tx, bill).Count(&active).Error; err != nil {
			return fmt.Errorf("failed to look for a refund alert: %w", err)
		}
		if active == 0 {
			return nil
		}
	}
	return syncCancelledOrderRefundAlertTx(tx, bill, newPaid, owed.TotalAmount, asPaid)
}

// billWithoutCancelledTx returns the bill as it is owed: without its cancelled
// orders, whose ids it returns too, and without the charges of the deliveries that
// ended with them. changed is false when that is the bill as it is. charges is
// what those deliveries cost when nothing else comes off.
func billWithoutCancelledTx(tx *gorm.DB, bill *Bill, newPaid int64, change billChange) (owed Bill, cancelled []uint, charges int64, changed bool, err error) {
	owed = *bill
	cancelled, delivery, err := cancelledOrdersOfBillTx(tx, bill, newPaid, change)
	if err != nil {
		return owed, nil, 0, false, err
	}
	if len(cancelled) > 0 {
		owed, changed, err = billWithoutOrdersTx(tx, bill, cancelled, delivery)
	}
	if err != nil || changed || max(bill.PaidAmount, newPaid) <= 0 {
		return owed, cancelled, 0, changed, err
	}
	// Their dishes were never on the bill, or left it before.
	charges, err = calledOffDeliveryChargesTx(tx, bill)
	owed.TotalAmount -= charges
	return owed, cancelled, charges, charges > 0, err
}

// cancelledOrdersOfBillTx returns the ids of a bill's cancelled orders. A refund
// on a bill that has no lines of orders and never held more than its total
// costs no query here, because then nothing depends on them.
//
// Up to 1.3.1 guest checkout for delivery did not link its lines to its order.
// When such a delivery was cancelled or failed and its lines are still there, the
// ids include 0, which stands for the lines of no order. Otherwise those are
// dishes that staff added by hand, and they stay. A delivery that was never paid
// is left out, because its bill is abandoned as it is, unless the bill goes on
// without it (changeDeliveryCalledOff).
//
// It also reports whether a guest's delivery is among them, whose fee and tip go
// even when it has no lines left.
func cancelledOrdersOfBillTx(tx *gorm.DB, bill *Bill, newPaid int64, change billChange) (orders []uint, delivery bool, err error) {
	overpaid := max(bill.PaidAmount, newPaid) > bill.TotalAmount+billPaymentAmountTolerance
	var cancelled []uint
	if overpaid || change == changeOrderCancelled || change == changeDeliveryCalledOff || strings.Contains(bill.Items, `"order_id"`) {
		if err := tx.Model(&Order{}).Where("bill_id = ? AND status = ?", bill.ID, OrderStatusOrderCancelled).
			Pluck("id", &cancelled).Error; err != nil {
			return nil, false, fmt.Errorf("failed to load cancelled orders of bill: %w", err)
		}
	}
	everPaid := bill.PaidAmount > 0 || newPaid > 0 || bill.SettledAt != nil || billStatusIsSettled(bill.Status)
	goesOn := change == changeDeliveryCalledOff
	if !billCanBeOfDelivery(bill) || everPaid && !overpaid && !strings.Contains(bill.Items, "{") ||
		!everPaid && !goesOn && len(cancelled) == 0 {
		return cancelled, false, nil
	}
	var calledOff []uint
	if err := tx.Model(&DeliveryOrder{}).
		Joins("JOIN orders ON orders.id = delivery_orders.order_id").
		Where("delivery_orders.bill_id = ? AND delivery_orders.status IN ? AND orders.created_by = ?",
			bill.ID, []DeliveryStatus{DeliveryStatusCancelled, DeliveryStatusFailed}, createdByGuestDelivery).
		Pluck("delivery_orders.order_id", &calledOff).Error; err != nil {
		return nil, false, fmt.Errorf("failed to load cancelled delivery of bill: %w", err)
	}
	if !everPaid && !goesOn {
		return slices.DeleteFunc(cancelled, func(id uint) bool { return slices.Contains(calledOff, id) }), false, nil
	}
	if len(calledOff) == 0 {
		return cancelled, false, nil
	}
	cancelled = append(cancelled, calledOff...)
	unlinked, err := unlinkedDeliveryLinesTx(tx, bill, calledOff)
	if err != nil {
		return nil, false, err
	}
	if unlinked {
		cancelled = append(cancelled, 0)
	}
	return cancelled, true, nil
}

// unlinkedDeliveryLinesTx tells whether a line of no order was made from one of
// these orders, which are of guest deliveries. Both have the same id.
func unlinkedDeliveryLinesTx(tx *gorm.DB, bill *Bill, orderIDs []uint) (bool, error) {
	lines, err := allBillLinesTx(tx, bill)
	if err != nil {
		return false, err
	}
	free := slices.DeleteFunc(slices.Clone(lines), func(line BillItem) bool { return line.OrderID != nil })
	if len(free) == 0 {
		return false, nil
	}
	var orders []Order
	if err := tx.Select("id", "items").Find(&orders, orderIDs).Error; err != nil {
		return false, fmt.Errorf("failed to load orders of cancelled delivery: %w", err)
	}
	for _, order := range orders {
		if len(linesOfOrder(lines, order.ID)) > 0 {
			continue // linked, so these lines are not of this order
		}
		items, err := parseOrderItemsSnapshot(order.Items)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(free, func(line BillItem) bool { return findOrderLineForBillItem(items, line) >= 0 }) {
			return true, nil
		}
	}
	return false, nil
}

// BillRemainingCents is what is still due on a bill. A settled bill owes nothing
// more, whatever was refunded since. One closed unpaid before settlement was
// recorded (no settled_at) still does.
func BillRemainingCents(status BillStatus, settledAt *time.Time, total, paid int64) int64 {
	if status == BillStatusPaid || status == BillStatusClosed && settledAt != nil {
		return 0
	}
	return max(total-paid, 0)
}

// RemainingCents is what is still due on the bill, see BillRemainingCents.
func (b *Bill) RemainingCents() int64 {
	return BillRemainingCents(b.Status, b.SettledAt, b.TotalAmount, b.PaidAmount)
}

// BillRefundDueCents is what has to go back to the guests of a bill: what is
// collected above what it owes without its cancelled orders. A bill that was
// paid in full keeps those lines until the refund, so its total does not show
// it. It only reads, and an unpaid bill costs no query.
func BillRefundDueCents(conn *gorm.DB, bill *Bill) (int64, error) {
	if bill.PaidAmount <= billPaymentAmountTolerance || bill.Status == BillStatusVoided {
		return 0, nil
	}
	owed := bill.TotalAmount
	if bill.Status != BillStatusAbandoned {
		without, _, _, _, err := billWithoutCancelledTx(conn, bill, bill.PaidAmount, changeRefund)
		if err != nil {
			return 0, err
		}
		owed = without.TotalAmount
	}
	if due := bill.PaidAmount - owed; due > billPaymentAmountTolerance {
		return due, nil
	}
	return 0, nil
}

// billCanBeOfDelivery is false for bills at a table or counter; those of guest
// deliveries have neither.
func billCanBeOfDelivery(bill *Bill) bool {
	return bill.TableID == 0 && bill.CounterID == nil
}

// AtTableOrCounter tells a check that guests sit at, which outlives a delivery
// sent from it, from the bill of a delivery.
func (b *Bill) AtTableOrCounter() bool {
	return !billCanBeOfDelivery(b)
}

// billWithoutOrdersTx returns the bill with the lines and totals it has without
// those orders, and false when that is the bill as it is. Order 0 stands for
// the lines of no order. The fee and driver tip of a cancelled or failed
// delivery go too; delivery tells that there can be one without lines.
func billWithoutOrdersTx(tx *gorm.DB, bill *Bill, orders []uint, delivery bool) (Bill, bool, error) {
	owed := *bill
	lines, err := allBillLinesTx(tx, bill)
	if err != nil {
		return owed, false, err
	}
	kept := slices.DeleteFunc(slices.Clone(lines), func(line BillItem) bool {
		orderID := uint(0)
		if line.OrderID != nil {
			orderID = *line.OrderID
		}
		return slices.Contains(orders, orderID)
	})
	if len(kept) == len(lines) && !delivery {
		return owed, false, nil
	}
	var business Business
	if err := tx.First(&business, bill.BusinessID).Error; err != nil {
		return owed, false, fmt.Errorf("failed to load business for cancelled orders: %w", err)
	}
	if err := ApplyBillTotals(tx, &owed, kept, &business); err != nil {
		return owed, false, err
	}
	if len(kept) == len(lines) && owed.TotalAmount == bill.TotalAmount {
		return *bill, false, nil
	}
	if len(kept) == 0 {
		owed.Items = "[]"
		return owed, true, nil
	}
	itemsJSON, err := json.Marshal(kept)
	if err != nil {
		return owed, false, fmt.Errorf("failed to marshal remaining bill items: %w", err)
	}
	owed.Items = string(itemsJSON)
	return owed, true, nil
}

// allBillLinesTx returns the lines of the bills.items snapshot, which also has
// lines older than bill_items, with the order each row is linked to, and any
// row the snapshot does not have.
func allBillLinesTx(tx *gorm.DB, bill *Bill) ([]BillItem, error) {
	lines, err := parseBillSnapshotTx(tx, bill.ID, bill.Items)
	if err != nil {
		return nil, err
	}
	var rows []BillItem
	if err := tx.Where("bill_id = ?", bill.ID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		if isMissingBillItemsRelationError(err) {
			return lines, nil
		}
		return nil, fmt.Errorf("failed to query bill items: %w", err)
	}
	for _, row := range rows {
		i := slices.IndexFunc(lines, func(line BillItem) bool { return line.ID == row.ID })
		if i < 0 {
			lines = append(lines, row)
		} else if row.OrderID != nil {
			lines[i].OrderID = row.OrderID
		}
	}
	return lines, nil
}

const cancelledOrderRefundAlertTitle = "Cancelled order left the bill overpaid"

// cancelledOrderRefundAlertLead starts every text about a refund for cancelled
// orders, so that a later one replaces it inside an alert about something else.
const cancelledOrderRefundAlertLead = "Cancelled order items"

const cancelledOrderRefundAlertReason = "cancelled_order_refund"

func cancelledOrderRefundText(bill *Bill, paid, owed int64, asPaid bool) string {
	where := "were taken off"
	if asPaid {
		where = "are still on"
	}
	return fmt.Sprintf(
		cancelledOrderRefundAlertLead+" %s bill %s. %d¢ is owed without them, but %d¢ is collected. Refund the guest %d¢.",
		where, bill.Label(), owed, paid, paid-owed,
	)
}

// syncCancelledOrderRefundAlertTx makes the bill's refund alert ask for what is
// collected above owed, or for nothing. asPaid tells that the cancelled lines
// are still on the bill.
//
// The database package can't import the alerts service (import cycle), so it
// writes the row directly. A bill has at most one active refund alert (unique
// index). One raised for something else, or for a delivery of the bill, keeps its
// text and gets this one added. It ends with the amount, except that of a delivery
// whose order was not cancelled: only staff know what its guests should get back,
// so it loses the added text and ends once nothing is collected.
func syncCancelledOrderRefundAlertTx(tx *gorm.DB, bill *Bill, paid, owed int64, asPaid bool) error {
	var active []OperationalAlert
	if err := activeRefundAlertsOfBill(tx, bill).Clauses(clause.Locking{Strength: "UPDATE"}).Order("id ASC").Find(&active).Error; err != nil {
		return fmt.Errorf("failed to load refund alert: %w", err)
	}

	overpaid := paid - owed
	if overpaid <= billPaymentAmountTolerance {
		for i := range active {
			text, _, asked := strings.Cut(active[i].Body, cancelledOrderRefundAlertLead)
			ends := active[i].Title == cancelledOrderRefundAlertTitle
			if active[i].ResourceType == OperationalAlertResourceTypeDelivery {
				ends = paid <= 0
				if asked && !ends {
					var err error
					if ends, err = deliveryEndedWithOrderTx(tx, active[i].ResourceID); err != nil {
						return err
					}
				}
			}
			switch {
			case ends:
				if err := resolveAlertsTx(tx, active[i:i+1], "system:refund", "refund recorded"); err != nil {
					return err
				}
			case asked:
				if err := saveRefundAlertTx(tx, &active[i], strings.TrimSpace(text), nil); err != nil {
					return err
				}
			}
		}
		return nil
	}

	body := cancelledOrderRefundText(bill, paid, owed, asPaid)
	// The dashboard writes its own text from reason, amount and bill.
	metadata := map[string]interface{}{
		"reason": cancelledOrderRefundAlertReason, "overpaid_cents": overpaid,
		"bill_id": bill.ID, "bill_number": bill.BillNumber, "display_number": bill.DisplayNumber,
	}
	if len(active) > 0 {
		alert := alertForCancelledOrders(active)
		if alert.Title != cancelledOrderRefundAlertTitle {
			text, _, _ := strings.Cut(alert.Body, cancelledOrderRefundAlertLead)
			body = strings.TrimSpace(strings.TrimSpace(text) + " " + body)
			metadata = nil
		}
		return saveRefundAlertTx(tx, alert, body, metadata)
	}
	return createRefundAlertTx(tx, bill, cancelledOrderRefundAlertTitle, body, metadata)
}

// activeRefundAlertsOfBill selects the refund alerts that staff still see on a
// bill and on its deliveries.
func activeRefundAlertsOfBill(tx *gorm.DB, bill *Bill) *gorm.DB {
	query := tx.Model(&OperationalAlert{}).
		Where("business_id = ? AND alert_type = ? AND status IN ?", bill.BusinessID, OperationalAlertTypePaymentRefundReview,
			[]OperationalAlertStatus{OperationalAlertStatusOpen, OperationalAlertStatusClaimed})
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&DeliveryOrder{}) { // focused SQLite tests own only some tables
		return query.Where("resource_type = ? AND resource_id = ?", OperationalAlertResourceTypeBill, int64(bill.ID))
	}
	return query.Where("(resource_type = ? AND resource_id = ?) OR (resource_type = ? AND resource_id IN (?))",
		OperationalAlertResourceTypeBill, int64(bill.ID), OperationalAlertResourceTypeDelivery,
		tx.Model(&DeliveryOrder{}).Select("id").Where("bill_id = ?", bill.ID))
}

// alertForCancelledOrders picks the alert that asks for the refund of cancelled
// orders: the one that does already, else that of the bill, else that of the
// delivery called off last.
func alertForCancelledOrders(active []OperationalAlert) *OperationalAlert {
	best := &active[len(active)-1]
	for i := range active {
		if strings.Contains(active[i].Body, cancelledOrderRefundAlertLead) {
			return &active[i]
		}
		if active[i].ResourceType == OperationalAlertResourceTypeBill {
			best = &active[i]
		}
	}
	return best
}

// deliveryEndedWithOrderTx tells that a called-off delivery took its order with
// it, so that what the bill owes without cancelled orders is without the delivery
// too. A guest's own delivery always counts as one (cancelledOrdersOfBillTx).
func deliveryEndedWithOrderTx(tx *gorm.DB, deliveryID int64) (bool, error) {
	var count int64
	if err := tx.Model(&DeliveryOrder{}).Joins("JOIN orders ON orders.id = delivery_orders.order_id").
		Where("delivery_orders.id = ? AND (orders.status = ? OR orders.created_by = ?)",
			deliveryID, OrderStatusOrderCancelled, createdByGuestDelivery).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("failed to load order of called-off delivery: %w", err)
	}
	return count > 0, nil
}

// CancelledOrderRefundAsked tells whether an open alert on the bill or one of its
// deliveries already asks for the refund of cancelled orders. Settling the bill
// keeps its amount right.
func CancelledOrderRefundAsked(db *gorm.DB, bill *Bill) (bool, error) {
	var count int64
	err := activeRefundAlertsOfBill(db, bill).Where("body LIKE ?", "%"+cancelledOrderRefundAlertLead+"%").Count(&count).Error
	return count > 0, err
}

func createRefundAlertTx(tx *gorm.DB, bill *Bill, title, body string, metadata map[string]interface{}) error {
	return createAlertForRefundTx(tx, bill.BusinessID, OperationalAlertResourceTypeBill, bill.ID, title, body, metadata)
}

func createAlertForRefundTx(tx *gorm.DB, businessID uint, resource OperationalAlertResourceType, resourceID uint, title, body string, metadata map[string]interface{}) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to marshal refund alert metadata: %w", err)
	}
	if err := tx.Create(&OperationalAlert{
		BusinessID:   businessID,
		AlertType:    OperationalAlertTypePaymentRefundReview,
		ResourceType: resource,
		ResourceID:   int64(resourceID),
		Priority:     OperationalAlertPriorityHigh,
		Status:       OperationalAlertStatusOpen,
		Title:        title,
		Body:         body,
		Metadata:     JSONRawMessage(raw),
		LastEventAt:  time.Now(),
	}).Error; err != nil {
		return fmt.Errorf("failed to record refund alert: %w", err)
	}
	return nil
}

// saveRefundAlertTx writes the text of an alert, and the given metadata keys
// next to those it has. An alert that already says so is left alone.
func saveRefundAlertTx(tx *gorm.DB, alert *OperationalAlert, body string, metadata map[string]interface{}) error {
	if alert.Body == body {
		return nil
	}
	now := time.Now()
	updates := map[string]interface{}{"body": body, "last_event_at": now, "updated_at": now}
	if metadata != nil {
		merged := map[string]interface{}{}
		if len(alert.Metadata) > 0 {
			if err := json.Unmarshal(alert.Metadata, &merged); err != nil {
				return fmt.Errorf("failed to parse refund alert metadata: %w", err)
			}
		}
		for key, value := range metadata {
			merged[key] = value
		}
		raw, err := json.Marshal(merged)
		if err != nil {
			return fmt.Errorf("failed to marshal refund alert metadata: %w", err)
		}
		updates["metadata"] = JSONRawMessage(raw)
	}
	if err := tx.Model(&OperationalAlert{}).Where("id = ?", alert.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update refund alert: %w", err)
	}
	return nil
}
