import type { Bill } from "@/api/bills";

/**
 * The status to show for a bill. A bill whose whole payment was given back
 * stays "paid" in the database, because reports read it; people should see
 * that the money went back.
 */
export function billDisplayStatus(
  bill: Pick<Bill, "status" | "total_amount" | "paid_amount">,
): string {
  return bill.status === "paid" && bill.total_amount > 0 && bill.paid_amount === 0
    ? "refunded"
    : bill.status;
}
