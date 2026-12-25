import { numberForInput } from "@/lib/amountForInput";
import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";

/**
 * Stock, thresholds and unit costs are not cents: 0.125 kg or $0.0035 a gram
 * are real values. The default two digits would silently round them.
 */
export const INVENTORY_FRACTION_DIGITS = 6;

export const parseInventoryCost = (
  raw: string,
  currency: string,
): number | null =>
  tryParseLocaleDecimal(raw, {
    currency,
    maxFractionDigits: INVENTORY_FRACTION_DIGITS,
  });

/**
 * For a refused "1.375", the two ways to write what was meant: "1.3750" and
 * "1375". Null when the text is wrong for another reason.
 */
export const ambiguousCostChoices = (
  raw: string,
  currency: string,
): { decimal: string; thousands: string } | null => {
  const text = raw.replace(/[\s\p{Sc}]/gu, "");
  if (!/^\d{1,3}[.,]\d{3}$/.test(text)) return null;
  if (parseInventoryCost(text, currency) !== null) return null;
  return { decimal: `${text}0`, thousands: text.replace(/\D/, "") };
};

/** A stored 1.125 shows as "1.1250", so it is not taken for 1,125 on save. */
export const inventoryCostText = (
  cost: number,
  locale = "en",
  currency = "",
): string => {
  const text = numberForInput(cost, locale, currency);
  return /^\d+[.,]\d{3}$/.test(text) ? `${text}0` : text;
};

export const parseInventoryDecimal = (raw: string): number | null =>
  tryParseLocaleDecimal(raw, { maxFractionDigits: INVENTORY_FRACTION_DIGITS });
