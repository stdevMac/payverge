import { applyDecimalBlur } from "@/components/ui/DecimalInput";

/**
 * The amount in a delivery price box, or null when it cannot be read. An empty
 * box is 0, so what is on screen is what gets saved.
 */
export function readMoneyField(text: string, currency: string): number | null {
  if (text.trim() === "") return 0;
  return applyDecimalBlur(text, {
    min: 0,
    step: 0.01,
    maxFractionDigits: 2,
    currency,
  }).value;
}
