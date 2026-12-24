/**
 * The idempotency key of an order that was sent but not confirmed yet, kept in
 * localStorage next to the cart. The cart survives a reload, so the key has to
 * survive it too: otherwise a guest whose response was lost reloads, submits
 * the restored cart again and the kitchen gets the order twice.
 *
 * A stored key is reused only for the same cart signature and only while the
 * cart itself would still be restored (see CART_EXPIRY_MS in page.tsx).
 */
const KEY_PREFIX = "payverge_order_submission_";

export interface OrderSubmission {
  signature: string;
  key: string;
}

export function readOrderSubmission(
  tableCode: string,
  signature: string,
  maxAgeMs: number,
): OrderSubmission | null {
  try {
    const raw = localStorage.getItem(`${KEY_PREFIX}${tableCode}`);
    if (!raw) return null;
    const stored = JSON.parse(raw) as
      | (Partial<OrderSubmission> & { timestamp?: unknown })
      | null;
    if (
      !stored ||
      typeof stored.key !== "string" ||
      !stored.key ||
      stored.signature !== signature ||
      typeof stored.timestamp !== "number" ||
      Date.now() - stored.timestamp > maxAgeMs
    ) {
      return null;
    }
    return { signature, key: stored.key };
  } catch {
    return null;
  }
}

export function storeOrderSubmission(
  tableCode: string,
  submission: OrderSubmission,
): void {
  try {
    localStorage.setItem(
      `${KEY_PREFIX}${tableCode}`,
      JSON.stringify({ ...submission, timestamp: Date.now() }),
    );
  } catch {
    // Storage unavailable: the in-memory key still covers retries on this page.
  }
}

export function clearOrderSubmission(tableCode: string): void {
  try {
    localStorage.removeItem(`${KEY_PREFIX}${tableCode}`);
  } catch {
    // best-effort
  }
}
