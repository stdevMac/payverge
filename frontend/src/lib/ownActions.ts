/**
 * What the person at this browser has just done. The server announces it to
 * every screen of the venue; here the dialog has already said it, so the toast
 * is left out. Other devices still show it.
 */
type OwnAction = "payment" | "approval" | "bill";

const KEEP_MS = 10_000;
const noted = new Map<string, number>();

const keyOf = (action: OwnAction, id: number) => `${action}:${id}`;

/** Call before the request too: the announcement can outrun the answer. */
export function noteOwnAction(action: OwnAction, id: number): void {
  const now = Date.now();
  noted.forEach((until, key) => {
    if (until <= now) noted.delete(key);
  });
  noted.set(keyOf(action, id), now + KEEP_MS);
}

/** The request failed, so the next announcement is somebody else's. */
export function forgetOwnAction(action: OwnAction, id: number): void {
  noted.delete(keyOf(action, id));
}

export function isOwnAction(action: OwnAction, id: unknown): boolean {
  return (
    typeof id === "number" && (noted.get(keyOf(action, id)) ?? 0) > Date.now()
  );
}
