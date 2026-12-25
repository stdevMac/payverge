import {
  buildCartSignature,
  type GuestOrderItemPayload,
} from "./_orderSubmission";

/**
 * The idempotency key of an order that was sent but not confirmed yet, kept in
 * localStorage next to the cart. The cart survives a reload, so the key has to
 * survive it too: otherwise a guest whose response was lost reloads, submits
 * the restored cart again and the kitchen gets the order twice.
 *
 * A stored key is reused only for the same cart signature and only while the
 * cart itself would still be restored (see CART_EXPIRY_MS in page.tsx).
 *
 * A changed cart gets a new key. The keys before it are kept in `earlier` and
 * sent along: only the server knows whether one of those orders arrived.
 */
const KEY_PREFIX = "payverge_order_submission_";
/** The server takes no more (MaxReplacedGuestOrders). */
const MAX_EARLIER = 20;

export interface OrderSubmission {
  signature: string;
  /** Empty when the guest gave up the cart the last key belonged to. */
  key: string;
  earlier?: string[];
}

/**
 * Up to 1.2.0 the signature carried prices. A guest whose order was on its way
 * while the server was upgraded presses again on the new page, and has to send
 * the old key: another one would be a second order.
 */
function withoutPrices(signature: string): string {
  const { tableCode, items } = JSON.parse(signature) as {
    tableCode: string;
    items: GuestOrderItemPayload[];
  };
  return buildCartSignature(tableCode, items);
}

function readStored(
  tableCode: string,
  maxAgeMs: number,
): OrderSubmission | null {
  try {
    const raw = localStorage.getItem(`${KEY_PREFIX}${tableCode}`);
    if (!raw) return null;
    const stored = JSON.parse(raw) as
      (Partial<OrderSubmission> & { timestamp?: unknown }) | null;
    if (
      !stored ||
      typeof stored.key !== "string" ||
      typeof stored.signature !== "string" ||
      typeof stored.timestamp !== "number" ||
      Date.now() - stored.timestamp > maxAgeMs
    ) {
      return null;
    }
    const earlier = Array.isArray(stored.earlier)
      ? stored.earlier.filter((key) => typeof key === "string" && key)
      : [];
    return {
      signature: stored.signature,
      key: stored.key,
      ...(earlier.length > 0 ? { earlier } : {}),
    };
  } catch {
    return null;
  }
}

export function readOrderSubmission(
  tableCode: string,
  signature: string,
  maxAgeMs: number,
): OrderSubmission | null {
  const stored = readStored(tableCode, maxAgeMs);
  if (!stored?.key) return null;
  try {
    return stored.signature === signature ||
      withoutPrices(stored.signature) === signature
      ? { ...stored, signature }
      : null;
  } catch {
    return null;
  }
}

/** Every key without an answer, oldest first: of this page and of another tab. */
function unanswered(
  tableCode: string,
  current: OrderSubmission | null,
  maxAgeMs: number,
): string[] {
  const keys = [readStored(tableCode, maxAgeMs), current].flatMap(
    (submission) =>
      submission ? [...(submission.earlier ?? []), submission.key] : [],
  );
  return [...new Set(keys)].filter(Boolean);
}

/** What to send now: the old key for the same cart, a new one for another. */
export function nextOrderSubmission(
  tableCode: string,
  signature: string,
  current: OrderSubmission | null,
  maxAgeMs: number,
  newKey: () => string,
): OrderSubmission & { earlier: string[] } {
  const same =
    current?.signature === signature && current.key
      ? current
      : // After a reload only the storage knows the cart whose answer was lost.
        readOrderSubmission(tableCode, signature, maxAgeMs);
  const key = same?.key ?? newKey();
  const submission = {
    signature,
    key,
    earlier: unanswered(tableCode, current, maxAgeMs)
      .filter((earlier) => earlier !== key)
      .slice(-MAX_EARLIER),
  };
  storeOrderSubmission(tableCode, submission);
  return submission;
}

/**
 * The guest emptied the cart. The same dishes added again are a new order, but
 * the last one may still have arrived, so its key stays among the earlier ones.
 */
export function abandonOrderSubmission(
  tableCode: string,
  current: OrderSubmission | null,
  maxAgeMs: number,
): OrderSubmission | null {
  const earlier = unanswered(tableCode, current, maxAgeMs).slice(-MAX_EARLIER);
  if (earlier.length === 0) return null;
  const submission = { signature: "", key: "", earlier };
  storeOrderSubmission(tableCode, submission);
  return submission;
}

/** The server said what became of these orders: nobody has to ask again. */
export function forgetOrderKeys(
  tableCode: string,
  current: OrderSubmission | null,
  answered: readonly string[],
): OrderSubmission | null {
  if (!current) return null;
  const open = (key: string) => key !== "" && !answered.includes(key);
  const submission = {
    signature: open(current.key) ? current.signature : "",
    key: open(current.key) ? current.key : "",
    earlier: (current.earlier ?? []).filter(open),
  };
  if (!submission.key && submission.earlier.length === 0) {
    clearOrderSubmission(tableCode);
    return null;
  }
  storeOrderSubmission(tableCode, submission);
  return submission;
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
