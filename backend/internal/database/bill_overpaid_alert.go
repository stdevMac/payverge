package database

import (
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	overpaidBillAlertTitle = "Bill is paid above its total"
	overpaidBillAlertLead  = "The new total of bill"
)

// RefundAskedIn tells whether the text of a bill's refund alert asks for a refund
// that syncCancelledOrderRefundAlertTx or alertOverpaidBillTx added to it, and
// returns the title, reason and amount that such an alert has on its own.
func RefundAskedIn(body string) (title, reason string, cents int64, asked bool) {
	switch {
	case strings.Contains(body, cancelledOrderRefundAlertLead):
		title, reason = cancelledOrderRefundAlertTitle, "cancelled_order_refund"
	case strings.Contains(body, overpaidBillAlertLead):
		title, reason = overpaidBillAlertTitle, "bill_overpaid"
	default:
		return "", "", 0, false
	}
	_, amount, _ := strings.Cut(body, "Refund the guest ")
	amount, _, _ = strings.Cut(amount, "¢")
	cents, err := strconv.ParseInt(amount, 10, 64)
	return title, reason, cents, err == nil
}

// alertOverpaidBillTx asks staff to refund a bill that repricing left below what
// is collected. It can only happen to a bill without stored rates, after the
// venue lowered its own. The caller holds the bill's row lock.
func alertOverpaidBillTx(tx *gorm.DB, bill *Bill) error {
	overpaid := bill.PaidAmount - bill.TotalAmount
	if overpaid <= billPaymentAmountTolerance {
		return nil
	}
	body := fmt.Sprintf(overpaidBillAlertLead+" %s is %d¢, but %d¢ is collected. Refund the guest %d¢.",
		bill.Label(), bill.TotalAmount, bill.PaidAmount, overpaid)
	metadata := map[string]interface{}{
		"reason": "bill_overpaid", "overpaid_cents": overpaid, "bill_id": bill.ID, "bill_number": bill.BillNumber,
		"display_number": bill.DisplayNumber,
	}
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
		return createRefundAlertTx(tx, bill, overpaidBillAlertTitle, body, metadata)
	}
	alert := &active[0]
	if alert.Title == overpaidBillAlertTitle {
		return saveRefundAlertTx(tx, alert, body, metadata)
	}
	// A bill has one active refund alert. One about something else keeps its text.
	text, _, _ := strings.Cut(alert.Body, overpaidBillAlertLead)
	return saveRefundAlertTx(tx, alert, strings.TrimSpace(strings.TrimSpace(text)+" "+body), nil)
}
