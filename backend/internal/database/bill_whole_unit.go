package database

import (
	"fmt"
	"time"

	"github.com/stdevmac/payverge/backend/internal/money"

	"gorm.io/gorm"
)

// RoundOpenBillToWholeUnits rounds the stored tax and service fee of an unpaid
// or partly paid bill to whole units of a whole-unit currency (JPY, CLP, COP,
// ...) and refreshes bill's money columns and status from the locked row.
//
// New bills are already rounded when priced. This is for the ones opened
// before that rule: their fractional total cannot be charged online. It works
// from the stored rows, not the venue's current rates, and carries only the
// rounding difference into the total, so a loyalty discount, a delivery fee or
// a driver tip stays as it was. The row is left alone when that would not
// leave a whole amount to pay (a fractional price, discount or earlier
// payment), when the new total would no longer exceed what is already paid,
// held or pending, or when those already cover the old total: they settle the
// bill as it stands, and rounding it up would leave a remainder nobody asked
// for. Paid, closed and voided bills are never touched. It reports whether the
// row was changed.
func RoundOpenBillToWholeUnits(bill *Bill, currency string, now time.Time) (bool, error) {
	if bill == nil || !money.ChargesWholeUnits(currency) {
		return false, nil
	}
	var changed bool
	err := db.Transaction(func(tx *gorm.DB) error {
		locked, err := loadProjectedBillForSplitTx(tx, bill.ID, true)
		if err != nil {
			return fmt.Errorf("lock bill for whole-unit rounding: %w", err)
		}
		before := locked.TotalAmount
		if err := roundLockedBillToWholeUnitsTx(tx, &locked, currency, now); err != nil {
			return err
		}
		changed = locked.TotalAmount != before
		bill.Subtotal = locked.Subtotal
		bill.TaxAmount = locked.TaxAmount
		bill.ServiceFeeAmount = locked.ServiceFeeAmount
		bill.TotalAmount = locked.TotalAmount
		bill.PaidAmount = locked.PaidAmount
		bill.Status = locked.Status
		return nil
	})
	return changed && err == nil, err
}

func roundLockedBillToWholeUnitsTx(tx *gorm.DB, bill *Bill, currency string, now time.Time) error {
	if bill.Status != BillStatusOpen && bill.Status != BillStatusPartial {
		return nil
	}
	tax := money.RoundToChargeableCents(bill.TaxAmount, currency)
	service := money.RoundToChargeableCents(bill.ServiceFeeAmount, currency)
	total := bill.TotalAmount + (tax - bill.TaxAmount) + (service - bill.ServiceFeeAmount)
	if total == bill.TotalAmount || total%100 != 0 || bill.PaidAmount%100 != 0 {
		return nil
	}
	held, err := activeHeldSplitCentsTx(tx, bill.ID, now)
	if err != nil {
		return fmt.Errorf("load split holds for whole-unit rounding: %w", err)
	}
	pending, err := activeOrdinaryPendingAlternativePaymentCentsTx(tx, bill.ID, nil, now)
	if err != nil {
		return fmt.Errorf("load pending payments for whole-unit rounding: %w", err)
	}
	committed := bill.PaidAmount + held + pending
	if total <= bill.PaidAmount || total < committed || committed >= bill.TotalAmount {
		return nil
	}

	if err := tx.Model(&Bill{}).Where("id = ?", bill.ID).Updates(map[string]interface{}{
		"tax_amount":         tax,
		"service_fee_amount": service,
		"total_amount":       total,
		"updated_at":         now,
	}).Error; err != nil {
		return fmt.Errorf("round bill to whole units: %w", err)
	}
	if err := createBillHistoryEventsTx(tx, bill, []BillHistoryEvent{{
		EventType: BillHistoryEventBillUpdated,
		Actor:     "system",
		Reason:    "Rounded to whole " + currency,
		Details: map[string]interface{}{
			"total_before": money.MajorFromCents(bill.TotalAmount),
			"total_after":  money.MajorFromCents(total),
		},
	}}); err != nil {
		return err
	}
	bill.TaxAmount, bill.ServiceFeeAmount, bill.TotalAmount = tax, service, total
	return nil
}
