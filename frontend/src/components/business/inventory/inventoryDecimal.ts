import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";

/**
 * Stock, thresholds and unit costs are not cents: 0.125 kg or $0.0035 a gram
 * are real values. The default two digits would silently round them.
 */
export const INVENTORY_FRACTION_DIGITS = 6;

export const parseInventoryDecimal = (raw: string): number | null =>
  tryParseLocaleDecimal(raw, { maxFractionDigits: INVENTORY_FRACTION_DIGITS });
