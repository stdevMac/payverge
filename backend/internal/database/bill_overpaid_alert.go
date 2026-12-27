package database

import (
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	overpaidBillAlertTitle  = "Bill is paid above its total"
	overpaidBillAlertLead   = "The new total of bill"
	overpaidBillAlertReason = "bill_overpaid"
)

// RefundAskedIn tells whether the text of a bill's refund alert asks for a refund
// that syncCancelledOrderRefundAlertTx or alertOverpaidBillTx added to it, and
// returns the title, reason and amount that such an alert has on its own.
func RefundAskedIn(body string) (title, reason string, cents int64, asked bool) {
	switch {
	case strings.Contains(body, cancelledOrderRefundAlertLead):
		title, reason = cancelledOrderRefundAlertTitle, cancelledOrderRefundAlertReason
	case strings.Contains(body, overpaidBillAlertLead):
		title, reason = overpaidBillAlertTitle, overpaidBillAlertReason
	default:
		return "", "", 0, false
	}
	_, amount, _ := strings.Cut(body, "Refund the guest ")
	amount, _, _ = strings.Cut(amount, "¢")
	cents, err := strconv.ParseInt(amount, 10, 64)
	return title, reason, cents, err == nil
}

// IsRefundRequest tells whether an alert with this reason only asks for a refund
// that settling the bill found.
func IsRefundRequest(reason any) bool {
	return reason == cancelledOrderRefundAlertReason || reason == overpaidBillAlertReason
}

// CutRefundRequest splits the text of an alert into what it is about and the
// refund that settling the bill added at its end.
func CutRefundRequest(body string) (text, request string) {
	at := len(body)
	for _, lead := range []string{cancelledOrderRefundAlertLead, overpaidBillAlertLead} {
		if i := strings.Index(body, lead); i >= 0 {
			at = min(at, i)
		}
	}
	return strings.TrimSpace(body[:at]), body[at:]
}

// RefundRequestNowTx returns the text that asks for what has to go back to the
// guests of a bill now, or "" when nothing has to or when the alert, its earlier
// events included, never asked for a refund. The caller holds the bill's row lock.
func RefundRequestNowTx(tx *gorm.DB, bill *Bill, alert *OperationalAlert) (string, error) {
	said := alert.Body + string(alert.Metadata)
	cancelled := strings.Contains(said, cancelledOrderRefundAlertLead) || strings.Contains(said, cancelledOrderRefundAlertReason)
	if !cancelled && !strings.Contains(said, overpaidBillAlertLead) && !strings.Contains(said, overpaidBillAlertReason) {
		return "", nil
	}
	due, err := BillRefundDueCents(tx, bill)
	if err != nil || due == 0 {
		return "", err
	}
	owed := bill.PaidAmount - due
	if !cancelled && owed == bill.TotalAmount {
		return overpaidBillText(bill), nil
	}
	return cancelledOrderRefundText(bill, bill.PaidAmount, owed, owed != bill.TotalAmount), nil
}

func overpaidBillText(bill *Bill) string {
	return fmt.Sprintf(overpaidBillAlertLead+" %s is %d¢, but %d¢ is collected. Refund the guest %d¢.",
		bill.Label(), bill.TotalAmount, bill.PaidAmount, bill.PaidAmount-bill.TotalAmount)
}

// alertOverpaidBillTx asks staff to refund a bill that repricing left below what
// is collected. It can only happen to a bill without stored rates, after the
// venue lowered its own. The caller holds the bill's row lock.
func alertOverpaidBillTx(tx *gorm.DB, bill *Bill) error {
	overpaid := bill.PaidAmount - bill.TotalAmount
	if overpaid <= billPaymentAmountTolerance {
		return nil
	}
	body := overpaidBillText(bill)
	metadata := map[string]interface{}{
		"reason": overpaidBillAlertReason, "overpaid_cents": overpaid, "bill_id": bill.ID, "bill_number": bill.BillNumber,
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
