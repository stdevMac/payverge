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
  if (chargesWholeUnits(currency)) return String(amount);
  const sign = new Intl.NumberFormat(
    moneyLocale(intlLocaleFor(locale), currency),
  )
    .formatToParts(1.5)
    .find(({ type }) => type === "decimal")?.value;
  return amount.toFixed(2).replace(".", sign ?? ".");
}
