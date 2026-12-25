import type { Order } from "@/api/orders";

/**
 * Payment state of a delivery order that was accepted before it was paid. The
 * order stays pending meanwhile, but the backend refuses another approval.
 * Null for every order that can be approved.
 */
export function deliveryPaymentState(
  order: Pick<Order, "delivery">,
  nowMs: number,
): "awaiting" | "expired" | null {
  const { delivery_status: status, payment_expires_at: expiresAt } =
    order.delivery ?? {};
  if (status !== "confirmed" || !expiresAt) return null;
  const expiresMs = new Date(expiresAt).getTime();
  if (!Number.isFinite(expiresMs)) return null;
  return expiresMs > nowMs ? "awaiting" : "expired";
}

/** Accepted, and nobody here can do more until the guest pays. */
export const waitsForGuestPayment = (order: Order): boolean =>
  order.status === "pending" && deliveryPaymentState(order, 0) !== null;
