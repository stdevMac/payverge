import { chargesWholeUnits } from "@/lib/currencyUnits";

const toCents = (amount: number) => Math.round(amount * 100);

/**
 * What a cash payment records and what goes back to the guest. Only the balance
 * is ever recorded: the server refuses more, and the rest is change.
 */
export function splitCashTender(
  received: number,
  remaining: number,
): { applied: number; change: number } {
  const change = Math.max(0, toCents(received) - toCents(remaining));
  return {
    applied: change > 0 ? remaining : received,
    change: change / 100,
  };
}

/**
 * Round amounts a guest is likely to hand over, above the balance. Built from
 * the size of the balance, so it works in any currency: 32.50 gives 35, 40, 50
 * and 100; 18300 gives 20000, 50000 and 100000.
 */
export function quickCashAmounts(remaining: number, currency: string): number[] {
  const balance = toCents(remaining);
  if (balance <= 0) return [];
  const magnitude = 10 ** Math.max(2, Math.floor(Math.log10(balance)));
  const amounts = [0.5, 1, 2, 5, 10, 20]
    .map((factor) => factor * magnitude)
    .filter((step) => !chargesWholeUnits(currency) || step % 100 === 0)
    .map((step) => (Math.floor(balance / step) + 1) * step);
  return Array.from(new Set(amounts))
    .filter((amount) => amount <= balance * 10)
    .sort((a, b) => a - b)
    .slice(0, 4)
    .map((cents) => cents / 100);
}
