import { isBillClosable } from "./billClosable";
import type { Bill } from "@/api/bills";

const bill = (status: string, total_amount: number, paid_amount: number) =>
  ({ status, total_amount, paid_amount }) as Bill;

it.each([
  ["empty", bill("open", 0, 0), true],
  ["covered", bill("open", 20, 20), true],
  ["covered, float noise", bill("open", 0.1 + 0.2, 0.3), true],
  ["overpaid", bill("open", 20, 25), true],
  ["unpaid", bill("open", 20, 0), false],
  ["one cent short", bill("open", 20, 19.99), false],
  ["paid", bill("paid", 20, 20), false],
  ["voided", bill("voided", 0, 0), false],
])("%s bill", (_name, value, closable) => {
  expect(isBillClosable(value)).toBe(closable);
});
