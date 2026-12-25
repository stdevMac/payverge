import { safeLocalStorage } from "./safeStorage";

const LAST_BILL_KEY = "payverge.guest.lastBill";
const ASKED_FOR_BILL_KEY = "payverge.guest.askedForBill";
const HANDLED_ORDERS_KEY = "payverge.guest.handledOrders";
/** Long enough to find the receipt on the way home, gone by the next visit. */
export const LAST_BILL_TTL_MS = 4 * 60 * 60 * 1000;

function readJSON(key: string): Record<string, unknown> | null {
  const raw = safeLocalStorage.getItem(key);
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

const sameTable = (a: unknown, b: string) =>
  typeof a === "string" && a.toUpperCase() === b.toUpperCase();

/**
 * Remember the bill this phone saw at a table, so its receipt and its orders
 * can still be found once the table has no open bill. Only the opaque token is
 * kept, on this phone only; the next bill it sees takes its place.
 */
export function rememberGuestBill(
  tableCode: string,
  token: string,
  now = Date.now(),
): void {
  if (!tableCode || !token) return;
  safeLocalStorage.setItem(
    LAST_BILL_KEY,
    JSON.stringify({ tableCode, token, at: now }),
  );
}

export function lastGuestBillToken(
  tableCode: string,
  now = Date.now(),
): string | null {
  const stored = readJSON(LAST_BILL_KEY);
  if (!stored || !sameTable(stored.tableCode, tableCode)) return null;
  const { token, at } = stored;
  if (typeof token !== "string" || !token || typeof at !== "number") return null;
  if (now - at > LAST_BILL_TTL_MS) {
    safeLocalStorage.removeItem(LAST_BILL_KEY);
    return null;
  }
  return token;
}

/** What the guest already put away for this bill, as "order id:status". */
export function readHandledOrders(token: string): string[] {
  const stored = readJSON(HANDLED_ORDERS_KEY);
  if (!stored || stored.token !== token || !Array.isArray(stored.orders)) {
    return [];
  }
  return stored.orders.filter((entry): entry is string => typeof entry === "string");
}

export function storeHandledOrders(token: string, orders: string[]): void {
  safeLocalStorage.setItem(
    HANDLED_ORDERS_KEY,
    JSON.stringify({ token, orders: orders.slice(-100) }),
  );
}

/** When this phone last asked the staff for this bill (ISO time). */
export function readAskedForBill(token: string): string | null {
  const stored = readJSON(ASKED_FOR_BILL_KEY);
  return stored?.token === token && typeof stored.at === "string"
    ? stored.at
    : null;
}

export function storeAskedForBill(token: string, at: string): void {
  safeLocalStorage.setItem(ASKED_FOR_BILL_KEY, JSON.stringify({ token, at }));
}
