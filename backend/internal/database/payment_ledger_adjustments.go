package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// A provider refund, a dispute and a dispute that was won change payments.amount
// in place, and each writes a dated row in payment_adjustments. Reports count
// what was sold on the day of the sale and every adjustment on its own day.
//
// The SQL below is shared by all reports. It expects the payments table under
// its own name.

// PaymentSoldAmountSQL and PaymentSoldTipSQL are what a payment brought in on
// the day of the sale: what is left of it now, without the adjustments since.
// Few payments have any, so the others do not look for them. The list of won
// disputes is read once per query: winning one clears the disputed cents.
var (
	PaymentSoldAmountSQL = paymentSoldSQL("amount", "amount_cents")
	PaymentSoldTipSQL    = paymentSoldSQL("tip_amount", "tip_cents")
)

// PaymentReversalLeftSQL holds for a reversed payment that still had money to
// take back. Without it, adjustments took everything, and they are the events.
const PaymentReversalLeftSQL = "(payments.amount <> 0 OR payments.tip_amount <> 0)"

func paymentSoldSQL(paymentColumn, adjustmentColumn string) string {
	return fmt.Sprintf(`(COALESCE(payments.%s, 0) - CASE
		WHEN payments.provider_refunded_cents > 0 OR payments.provider_disputed_cents > 0
			OR payments.id IN (SELECT won_disputes.payment_id FROM payment_adjustments won_disputes WHERE won_disputes.kind = 'dispute_won') THEN (
			SELECT CAST(COALESCE(SUM(sale_adjustments.%s), 0) AS BIGINT)
			FROM payment_adjustments sale_adjustments
			WHERE sale_adjustments.payment_id = payments.id)
		ELSE 0 END)`, paymentColumn, adjustmentColumn)
}

// IsReversal reports whether the event changes an earlier payment instead of
// being one: a refund, a reversal, a dispute or a dispute that was won.
func (e RecognizedPaymentEvent) IsReversal() bool {
	return e.Source == recognizedPaymentSourceReversal
}

func paymentAdjustmentBaseQuery(businessID *uint, startDate, endDate time.Time) *gorm.DB {
	query := db.Table("payment_adjustments").
		Joins("JOIN payments ON payments.id = payment_adjustments.payment_id").
		Joins("JOIN bills ON bills.id = payment_adjustments.bill_id").
		Where("payment_adjustments.occurred_at >= ? AND payment_adjustments.occurred_at < ?", startDate, endDate)
	if businessID != nil {
		query = query.Where("payment_adjustments.business_id = ?", *businessID)
	}
	return query
}

func appendPaymentAdjustmentEvents(rows *[]paymentLedgerQueryRow, businessID *uint, startDate, endDate time.Time) error {
	return appendPaymentLedgerRows(rows, paymentAdjustmentBaseQuery(businessID, startDate, endDate).
		Select(paymentEventColumns("payment_adjustments.amount_cents", "payment_adjustments.tip_cents",
			recognizedPaymentSourceReversal, "payment_adjustments.occurred_at")))
}

func appendPaymentAdjustmentSummary(summary *RecognizedPaymentSummary, businessID *uint, startDate, endDate time.Time) error {
	methodExpr := paymentSummaryMethodExpression()
	return appendPaymentLedgerSummaryRows(summary, paymentAdjustmentBaseQuery(businessID, startDate, endDate).
		Select(paymentSummarySelect(methodExpr, "payment_adjustments.amount_cents", "payment_adjustments.tip_cents", false)).
		Group(methodExpr))
}

func appendPaymentAdjustmentMonthlySummary(summaries map[string]RecognizedPaymentSummary, businessID *uint, startDate, endDate time.Time) error {
	methodExpr := paymentSummaryMethodExpression()
	monthExpr := paymentLedgerMonthKeyExpression("payment_adjustments.occurred_at")
	return appendPaymentLedgerMonthlySummaryRows(summaries, paymentAdjustmentBaseQuery(businessID, startDate, endDate).
		Select(paymentMonthlySummarySelect(monthExpr, methodExpr, "payment_adjustments.amount_cents", "payment_adjustments.tip_cents", false)).
		Group(monthExpr+", "+methodExpr))
}

// recordPaymentAdjustmentTx dates a change of a payment's amount. The caller
// holds the payment's row lock and changes the amount in the same transaction.
func recordPaymentAdjustmentTx(tx *gorm.DB, bill *Bill, paymentID uint, kind PaymentAdjustmentKind, amount, tip int64, at time.Time) error {
	if amount == 0 && tip == 0 {
		return nil
	}
	if err := tx.Create(&PaymentAdjustment{
		BusinessID: bill.BusinessID, BillID: bill.ID, PaymentID: paymentID,
		Kind: kind, AmountCents: amount, TipCents: tip, OccurredAt: at.UTC(),
	}).Error; err != nil {
		return fmt.Errorf("failed to record %s of payment %d: %w", kind, paymentID, err)
	}
	return nil
}
