package database

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// PriceRates returns the tax and service fee percentages the bill is priced
// with: its own, so that a new venue rate never changes a bill guests already
// saw or paid part of. A bill from before they were stored takes the venue's.
func (b *Bill) PriceRates(business *Business) (taxRate, serviceFeeRate float64) {
	if business != nil {
		taxRate, serviceFeeRate = business.TaxRate, business.ServiceFeeRate
	}
	if b != nil && b.TaxRate != nil {
		taxRate = *b.TaxRate
	}
	if b != nil && b.ServiceFeeRate != nil {
		serviceFeeRate = *b.ServiceFeeRate
	}
	return taxRate, serviceFeeRate
}

// KeepRates stores the venue's rates on a new bill. Use the business the bill's
// totals were computed with.
func (b *Bill) KeepRates(business *Business) {
	taxRate, serviceFeeRate := b.PriceRates(business)
	b.TaxRate, b.ServiceFeeRate = &taxRate, &serviceFeeRate
}

// keepBillRatesTx is KeepRates for a new bill whose creator did not set them.
func keepBillRatesTx(tx *gorm.DB, bill *Bill) error {
	if bill.TaxRate != nil && bill.ServiceFeeRate != nil {
		return nil
	}
	var business Business
	err := tx.Select("id", "tax_rate", "service_fee_rate").Take(&business, bill.BusinessID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil // the insert decides about a venue that does not exist
	}
	if err != nil {
		return fmt.Errorf("failed to load rates for bill: %w", err)
	}
	bill.KeepRates(&business)
	return nil
}
