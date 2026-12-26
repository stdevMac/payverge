package database

import (
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	undoneBillAlertTitle = "Payment removed from a closed bill"
	// The ends of the two texts below. What follows them in an alert is about
	// something else.
	undoneBillStaysClosedEnd = "The closed bill cannot be opened again."
	undoneBillReopenedEnd    = "New orders go to the other bill."
)

// reopenBesideNewBillTx returns the status that a paid bill gets when a payment
// on it was undone and status, open or partial, is due. Any other status is
// returned as it is.
//
// The table or counter may already have the bill of the next guests. Two active
// bills there would trip the unique index, and new orders could land on the
// wrong one. So the old bill opens without a place: it takes payments, but no
// orders. Its former place stays in the history, and an alert names the bill.
//
// A bill that a delivery hangs on stays paid, because without its table the
// delivery would decide what becomes of it.
func reopenBesideNewBillTx(tx *gorm.DB, bill *Bill, status BillStatus, missing int64, updates map[string]interface{}) (BillStatus, error) {
	if !billStatusIsSettled(bill.Status) || billStatusIsSettled(status) {
		return status, nil
	}
	open, err := otherActiveBillOfSlotTx(tx, bill)
	if err != nil || open == nil {
		return status, err
	}
	metadata := map[string]interface{}{
		"bill_id": bill.ID, "bill_number": bill.BillNumber,
		"open_bill_id": open.ID, "open_bill_number": open.BillNumber,
		"display_number": bill.DisplayNumber, "open_display_number": open.DisplayNumber,
	}
	var deliveries int64
	if err := tx.Model(&DeliveryOrder{}).Where("bill_id = ?", bill.ID).Count(&deliveries).Error; err != nil {
		return "", fmt.Errorf("failed to check deliveries of bill %d: %w", bill.ID, err)
	}
	if deliveries > 0 {
		metadata["reason"], metadata["missing_cents"] = "undo_table_taken", missing
		return bill.Status, alertUndoneBillTx(tx, bill, metadata, fmt.Sprintf(
			"A payment on bill %s was removed because it should not have counted, so %d¢ is missing. "+
				"Bill %s is already open at the same place. If the guest still owes the money, add it to a bill that is open. %s",
			bill.Label(), missing, open.Label(), undoneBillStaysClosedEnd))
	}

	place, err := billPlaceNameTx(tx, bill)
	if err != nil {
		return "", err
	}
	updates["table_id"], updates["counter_id"] = nil, nil
	if err := createBillHistoryEventsTx(tx, bill, []BillHistoryEvent{{
		BillID: bill.ID, BusinessID: bill.BusinessID, EventType: BillHistoryEventBillReopened, Actor: "system",
		Details: map[string]interface{}{
			"former_place": place, "table_id": bill.TableID, "counter_id": bill.CounterID,
			"open_bill_id": open.ID, "open_bill_number": open.BillNumber,
		},
	}}); err != nil {
		return "", err
	}
	metadata["reason"], metadata["former_place"] = "undo_bill_reopened", place
	return status, alertUndoneBillTx(tx, bill, metadata, fmt.Sprintf(
		"A payment on bill %s was removed because it should not have counted. The bill is open again and shows what is due. "+
			"Collect it on bill %s, not on bill %s, which is open at the same place. %s",
		bill.Label(), bill.Label(), open.Label(), undoneBillReopenedEnd))
}

// billPlaceNameTx is the name of the bill's table or counter, or "".
func billPlaceNameTx(tx *gorm.DB, bill *Bill) (string, error) {
	if bill.TableID == 0 {
		name, err := CounterName(tx, bill.BusinessID, bill.CounterID)
		if err != nil {
			return "", fmt.Errorf("failed to load the counter of bill %d: %w", bill.ID, err)
		}
		return name, nil
	}
	var names []string
	if err := tx.Model(&Table{}).Where("id = ? AND business_id = ?", bill.TableID, bill.BusinessID).
		Limit(1).Pluck("name", &names).Error; err != nil {
		return "", fmt.Errorf("failed to load the table of bill %d: %w", bill.ID, err)
	}
	return strings.Join(names, ""), nil
}

// alertUndoneBillTx tells staff what became of a bill that lost a payment.
func alertUndoneBillTx(tx *gorm.DB, bill *Bill, metadata map[string]interface{}, body string) error {
	var active []OperationalAlert
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("business_id = ? AND alert_type = ? AND status IN ? AND resource_type = ? AND resource_id = ?",
			bill.BusinessID, OperationalAlertTypePaymentRefundReview,
			[]OperationalAlertStatus{OperationalAlertStatusOpen, OperationalAlertStatusClaimed},
			OperationalAlertResourceTypeBill, int64(bill.ID)).
		Limit(1).Find(&active).Error; err != nil {
		return fmt.Errorf("failed to load refund alert: %w", err)
	}
	if len(active) == 0 {
		return createRefundAlertTx(tx, bill, undoneBillAlertTitle, body, metadata)
	}
	// A bill has one active refund alert, so what it already says stays behind.
	alert, rest := &active[0], active[0].Body
	if alert.Title == undoneBillAlertTitle {
		for _, end := range []string{undoneBillStaysClosedEnd, undoneBillReopenedEnd} {
			if _, after, found := strings.Cut(rest, end); found {
				rest = after
			}
		}
	} else if err := tx.Model(&OperationalAlert{}).Where("id = ?", alert.ID).Update("title", undoneBillAlertTitle).Error; err != nil {
		return fmt.Errorf("failed to update refund alert: %w", err)
	}
	return saveRefundAlertTx(tx, alert, strings.TrimSpace(body+" "+strings.TrimSpace(rest)), metadata)
}

// ReopenedWithoutPlace tells the bills of reopenBesideNewBillTx, and few others,
// from those of deliveries without a query. settled_at keeps the first time a
// bill was settled, so a reopened bill has it while it is open, and closes later.
func ReopenedWithoutPlace(tableID uint, counterID *uint, settledAt, closedAt *time.Time) bool {
	return tableID == 0 && counterID == nil && settledAt != nil &&
		(closedAt == nil || closedAt.Sub(*settledAt) > time.Second)
}

// FormerPlaces reads the names of the places that reopened bills had, by bill
// id, and makes no query without such bills. A failure only costs the name on the card.
func FormerPlaces(db *gorm.DB, billIDs []uint) map[uint]string {
	if len(billIDs) == 0 {
		return nil
	}
	var events []BillHistoryEvent
	if err := db.Select("id", "bill_id", "details").
		Where("bill_id IN ? AND event_type = ?", billIDs, BillHistoryEventBillReopened).
		Order("id").Find(&events).Error; err != nil {
		log.Printf("former places of bills: %v", err)
	}
	places := make(map[uint]string, len(events))
	for _, event := range events {
		if place, ok := event.Details["former_place"].(string); ok {
			places[event.BillID] = place
		}
	}
	return places
}
