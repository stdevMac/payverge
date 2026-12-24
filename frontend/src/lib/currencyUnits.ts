// Currencies the payment providers charge without a fractional part. Mirrors
// ChargesWholeUnits in backend/internal/money/wholeunit.go.
const WHOLE_UNIT_CURRENCIES = new Set([
  "BIF", "CLP", "COP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "MGA",
  "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF",
]);

// Only for reading amounts. Follows threeDecimalCurrencies in
// backend/internal/money/minorunits.go, without IQD: Iraqi prices are whole
// dinars in the thousands, so 15.000 is never fifteen.
const THREE_DECIMAL_CURRENCIES = new Set([
  "BHD", "JOD", "KWD", "LYD", "OMR", "TND",
]);

const normalizeCode = (code?: string) => (code ?? "").trim().toUpperCase();

/** True when an amount with cents cannot be charged in this currency. */
export function chargesWholeUnits(currencyCode?: string): boolean {
  return WHOLE_UNIT_CURRENCIES.has(normalizeCode(currencyCode));
}

/** True when prices in this currency are written with three decimals (1.250). */
export function usesThreeDecimals(currencyCode?: string): boolean {
  return THREE_DECIMAL_CURRENCIES.has(normalizeCode(currencyCode));
}

/**
 * The guest hint "for example 1500 or 1500.50" without its second example, in
 * any language, when the currency takes no decimals.
 */
export function amountExampleFor(hint: string, currencyCode?: string): string {
  return chargesWholeUnits(currencyCode)
    ? hint.replace(/(1500)[^\d]{1,16}1500[.,]50/u, "$1")
    : hint;
}
