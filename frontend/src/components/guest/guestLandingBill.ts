export type GuestLandingBillInput = {
  total_amount: number;
  paid_amount?: number;
  status?: string;
};

/** What the guest still owes. A settled bill owes nothing, even after a refund. */
export function guestBillAmountDue(bill: GuestLandingBillInput): number {
  if (bill.status === "paid" || bill.status === "closed") return 0;
  const paid = Number(bill.paid_amount ?? 0);
  return Math.max(Number(bill.total_amount ?? 0) - paid, 0);
}

/**
 * The `bill.billStatus.*` label for a status. Guests read a bill staff voided
 * or gave up on as closed; those two have no label of their own.
 */
export function guestBillStatusKey(status?: string): string {
  if (status === "voided" || status === "abandoned") return "closed";
  return status || "open";
}

export function guestLandingBillPresentation(bill: GuestLandingBillInput): {
  amount: number;
  statusKey: string;
} {
  const paid = Number(bill.paid_amount ?? 0);
  const total = Number(bill.total_amount ?? 0);
  const remaining = guestBillAmountDue(bill);
  if (bill.status === "partial" || (paid > 0 && remaining > 0)) {
    return { amount: remaining, statusKey: "partial" };
  }
  // An open bill without dishes owes nothing either, and nobody paid it.
  if (bill.status === "paid" || (total > 0 && remaining <= 0)) {
    return { amount: 0, statusKey: "paid" };
  }
  return { amount: total, statusKey: guestBillStatusKey(bill.status) };
}
