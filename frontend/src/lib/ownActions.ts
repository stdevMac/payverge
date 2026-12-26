/**
 * What the person at this browser has just done. The server announces it to
 * every screen of the venue; here the dialog has already said it, so the toast
 * is left out. Other devices still show it.
 */
type OwnAction = "payment" | "approval" | "bill" | "cancel";

/** An order or bill id; for a payment or a new bill, the key sent with the request. */
type OwnActionId = number | string;

const KEEP_MS = 10_000;
const noted = new Map<string, number>();

const keyOf = (action: OwnAction, id: OwnActionId) => `${action}:${id}`;

/** Call before the request too: the announcement can outrun the answer. */
export function noteOwnAction(action: OwnAction, id: OwnActionId): void {
  const now = Date.now();
  noted.forEach((until, key) => {
    if (until <= now) noted.delete(key);
  });
  noted.set(keyOf(action, id), now + KEEP_MS);
}

/** True once per note, for something that is announced a single time. */
export function takeOwnAction(action: OwnAction, id: unknown): boolean {
  if (!isOwnAction(action, id)) return false;
  noted.delete(keyOf(action, id as OwnActionId));
  return true;
}

/** The request failed, so the next announcement is somebody else's. */
export function forgetOwnAction(action: OwnAction, id: OwnActionId): void {
  noted.delete(keyOf(action, id));
}

export function isOwnAction(action: OwnAction, id: unknown): boolean {
  return (
    (typeof id === "number" || typeof id === "string") &&
    (noted.get(keyOf(action, id)) ?? 0) > Date.now()
  );
}
