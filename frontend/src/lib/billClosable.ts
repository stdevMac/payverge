import type { Bill } from "@/api/bills";

/**
 * Same rule as the backend's close endpoint: only an open bill with nothing
 * left to pay can be closed. An unpaid bill needs a payment or a void.
 */
export function isBillClosable(
  bill: Pick<Bill, "status" | "total_amount" | "paid_amount">,
): boolean {
  return (
    bill.status === "open" &&
    Math.round((bill.total_amount - bill.paid_amount) * 100) <= 0
  );
}
