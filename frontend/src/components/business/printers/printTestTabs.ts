/** Test helpers that let one jsdom document stand in for several tabs. */

/**
 * Shows or hides the page. `silent` skips the event, for a tab that opens while
 * the ones mounted so far stay in the background.
 */
export function setVisibility(
  state: "visible" | "hidden",
  { silent = false } = {},
): void {
  Object.defineProperty(document, "visibilityState", {
    configurable: true,
    get: () => state,
  });
  if (!silent) document.dispatchEvent(new Event("visibilitychange"));
}

/** An exclusive, first come first served LockManager. */
export function fakeLockManager() {
  const tails = new Map<string, Promise<unknown>>();
  return {
    request(name: string, callback: () => unknown): Promise<unknown> {
      const turn = (tails.get(name) ?? Promise.resolve()).then(callback);
      tails.set(
        name,
        turn.catch(() => {}),
      );
      return turn;
    },
  };
}
