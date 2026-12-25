import { chargesWholeUnits } from "@/lib/currencyUnits";
import { intlLocaleFor, moneyLocale } from "@/utils/intlLocale";

/**
 * An amount as text for an editable field: the decimal sign of the reader's
 * language, all the cents and no thousands sign ("24900,50"), so that
 * tryParseLocaleDecimal reads it back unchanged.
 */
export function amountForInput(
  amount: number,
  currency: string,
  locale: string,
): string {
  if (chargesWholeUnits(currency))
    return numberForInput(amount, locale, currency);
  return amount.toFixed(2).replace(".", decimalSign(locale, currency));
}

/**
 * A stored number as text for an editable field: its own digits, no added
 * zeros ("8,5"). Pass the venue's currency, which decides the sign in Spanish.
 */
export function numberForInput(
  value: number,
  locale: string,
  currency = "",
): string {
  return String(value).replace(".", decimalSign(locale, currency));
}

function decimalSign(locale: string, currency: string): string {
  const sign = new Intl.NumberFormat(
    moneyLocale(intlLocaleFor(locale), currency),
  )
    .formatToParts(1.5)
    .find(({ type }) => type === "decimal")?.value;
  return sign === "," ? "," : ".";
}
