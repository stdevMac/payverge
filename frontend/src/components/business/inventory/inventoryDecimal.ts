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

/** A stored 1.125 shows as "1.1250", so it is not taken for 1,125 on save. */
export const inventoryCostText = (cost: number): string => {
  const text = String(cost);
  return /^\d+\.\d{3}$/.test(text) ? `${text}0` : text;
};

export const parseInventoryDecimal = (raw: string): number | null =>
  tryParseLocaleDecimal(raw, { maxFractionDigits: INVENTORY_FRACTION_DIGITS });
