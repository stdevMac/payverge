import { billDisplayStatus } from "./billDisplayStatus";

it.each([
  ["paid", 290, 0, "refunded"],
  ["paid", 290, 290, "paid"],
  // Part of the money went back: the bill still has a payment.
  ["paid", 290, 100, "paid"],
  // Nothing to pay, so nothing was given back.
  ["paid", 0, 0, "paid"],
  ["open", 290, 0, "open"],
  ["voided", 290, 0, "voided"],
] as const)("shows %s with total %s and paid %s as %s", (status, total, paid, shown) => {
  expect(
    billDisplayStatus({ status, total_amount: total, paid_amount: paid } as never),
  ).toBe(shown);
});
