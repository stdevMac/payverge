package money

import (
	"math"
	"strings"
)

// ChargesWholeUnits reports whether guests can only be charged whole major
// units of a currency. That is every zero-decimal currency plus COP: ISO 4217
// gives COP two decimals and we store it that way, but Mercado Pago rejects
// fractional COP amounts. DecimalDigits stays ISO-correct for the providers
// that do take COP centavos.
func ChargesWholeUnits(code string) bool {
	c := strings.ToUpper(strings.TrimSpace(code))
	return c == "COP" || DecimalDigits(c) == 0
}

// FloorToChargeableCents rounds a positive stored-cents amount down to what
// the currency can actually be charged in; other currencies pass unchanged.
func FloorToChargeableCents(cents int64, code string) int64 {
	if !ChargesWholeUnits(code) {
		return cents
	}
	return cents - cents%100
}

// RoundToChargeableCents rounds a stored-cents amount half away from zero to
// what the currency can actually be charged in; other currencies pass unchanged.
func RoundToChargeableCents(cents int64, code string) int64 {
	if !ChargesWholeUnits(code) {
		return cents
	}
	return roundDiv(cents, 100) * 100
}

// IsChargeablePrice reports whether a price in major units can be stored and
// charged exactly as written: whole units in a whole-unit currency, at most two
// decimals in every other one (amounts are stored in 1/100 units, also for KWD).
func IsChargeablePrice(major float64, code string) bool {
	return math.Abs(major-ChargeablePrice(major, code)) < 1e-6
}

// ChargeablePrice rounds a price in major units to what IsChargeablePrice accepts.
func ChargeablePrice(major float64, code string) float64 {
	return MajorFromCents(RoundToChargeableCents(CentsFromMajor(major), code))
}
