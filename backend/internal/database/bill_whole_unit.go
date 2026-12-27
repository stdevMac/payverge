package database

import (
	"errors"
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
	reserved, err := billReservationsTx(tx, bill, reservationsBeside{}, now)
	if err != nil {
		return fmt.Errorf("load reservations for whole-unit rounding: %w", err)
	}
	pending, err := activeOrdinaryPendingAlternativePaymentCentsTx(tx, bill.ID, nil, now)
	if err != nil {
		return fmt.Errorf("load pending payments for whole-unit rounding: %w", err)
	}
	committed := bill.PaidAmount + reserved.all() + pending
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

// ErrAmountHasDecimals refuses an amount with decimals in a currency without
// them, such as half a yen.
var ErrAmountHasDecimals = errors.New("amounts in this currency cannot have decimals")

// RequireChargeableCentsTx refuses cents that the currency of the business
// cannot be charged in. It only queries when there is a fraction to judge.
func RequireChargeableCentsTx(tx *gorm.DB, businessID uint, cents int64) error {
	if cents%100 == 0 {
		return nil
	}
	var currency string
	if err := tx.Model(&Business{}).Where("id = ?", businessID).Pluck("default_currency", &currency).Error; err != nil {
		return fmt.Errorf("load currency of business %d: %w", businessID, err)
	}
	if money.ChargesWholeUnits(currency) {
		return ErrAmountHasDecimals
	}
	return nil
}

// requireChargeableAmountsTx does the same for a counter payment. The exact rest
// of the bill always passes: a bill from before whole-unit rounding, or with an
// earlier half-unit payment, must still be payable.
func requireChargeableAmountsTx(tx *gorm.DB, bill *Bill, amount, tip int64) error {
	if err := RequireChargeableCentsTx(tx, bill.BusinessID, tip); err != nil {
		return err
	}
	if amount == bill.TotalAmount-bill.PaidAmount {
		return nil
	}
	return RequireChargeableCentsTx(tx, bill.BusinessID, amount)
}
