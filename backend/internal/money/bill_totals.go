package money

import (
	"math"
	"strings"
)

// CentsFromMajor converts a major-unit amount received from the JSON/API
// boundary into the platform's canonical integer-cent representation.
func CentsFromMajor(value float64) int64 {
	return int64(math.Round(value * 100))
}

// MajorFromCents converts canonical cents back to the two-decimal API shape.
// Keeping this conversion at the boundary prevents repeated float arithmetic
// from becoming part of bill-total calculations.
func MajorFromCents(cents int64) float64 {
	return float64(cents) / 100
}

// PercentageCents applies ratePercent (8.875 means 8.875%) to a cent amount.
// Rounding rule: half-up once on the final cent (18637.5 → 18638). The rate
// is kept to millipercent so 8.875 is not snapped to 8.88 first (#228/#537).
//
// currency is the one the amount is billed in. When guests can only be charged
// whole units of it (ChargesWholeUnits), the single half-up rounding lands on
// the whole unit instead of the cent, so the row can be collected as shown.
func PercentageCents(cents int64, ratePercent float64, currency string) int64 {
	milliPercent := int64(math.Round(ratePercent * 1000))
	return roundShare(cents*milliPercent, 100000, currency)
}

// BasisPointsCents is PercentageCents for a rate held in basis points
// (1000 = 10%), used by percentage offers.
func BasisPointsCents(cents, basisPoints int64, currency string) int64 {
	return roundShare(cents*basisPoints, 10000, currency)
}

// roundShare divides once, half-up, to the smallest amount the currency can be
// charged in. Rounding to the cent first and to the unit afterwards would turn
// 0.4999 into a whole unit.
func roundShare(numerator, denominator int64, currency string) int64 {
	if ChargesWholeUnits(currency) {
		denominator *= 100
		return (numerator + denominator/2) / denominator * 100
	}
	return (numerator + denominator/2) / denominator
}

// BillTotalsCents returns tax, service fee, and gross total in integer cents.
// Tax and service fee are rounded separately for the billing currency, and the
// total is their plain sum with the subtotal, so the printed rows always add up.
func BillTotalsCents(subtotalCents int64, taxRate, serviceFeeRate float64, currency string) (int64, int64, int64) {
	if subtotalCents < 0 {
		subtotalCents = 0
	}
	taxCents := PercentageCents(subtotalCents, taxRate, currency)
	serviceFeeCents := PercentageCents(subtotalCents, serviceFeeRate, currency)
	return taxCents, serviceFeeCents, subtotalCents + taxCents + serviceFeeCents
}

// OptionSurcharge is the minimal option shape needed for line-subtotal math.
// Callers pass PriceChange in major units (dollars), matching MenuItemOption.
type OptionSurcharge struct {
	PriceChange float64
}

// OptionTotalCents sums option surcharges in integer cents.
func OptionTotalCents(options []OptionSurcharge) int64 {
	var total int64
	for _, option := range options {
		total += CentsFromMajor(option.PriceChange)
	}
	return total
}

// IsInformationalBillLine reports whether a bill/order line is priced only for
// display (bundle children) and must never contribute to bill money totals.
// Discount lines are billable (negative) and are NOT informational.
func IsInformationalBillLine(itemType string) bool {
	return strings.EqualFold(strings.TrimSpace(itemType), "bundle_item")
}

// LineSubtotalCents is the single source of truth for one bill line's money
// contribution before tax/service:
//   - bundle_item → always 0 (price lives on the parent bundle line)
//   - discount → trust the provided subtotal (may be negative)
//   - otherwise → (unit price + option surcharges) × quantity, never below
//     zero because of its options
//
// existingSubtotalMajor is only used for discount lines (and as a fallback when
// quantity is non-positive so we do not invent money from a bad qty).
func LineSubtotalCents(itemType string, unitPriceMajor float64, quantity int, options []OptionSurcharge, existingSubtotalMajor float64) int64 {
	if IsInformationalBillLine(itemType) {
		return 0
	}
	if strings.EqualFold(strings.TrimSpace(itemType), "discount") {
		return CentsFromMajor(existingSubtotalMajor)
	}
	if quantity <= 0 {
		return CentsFromMajor(existingSubtotalMajor)
	}
	unitCents := CentsFromMajor(unitPriceMajor) + OptionTotalCents(options)
	if unitPriceMajor >= 0 {
		unitCents = max(unitCents, 0) // cheaper options do not pay for other dishes
	}
	return unitCents * int64(quantity)
}
