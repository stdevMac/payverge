"use client";

import { useEffect, useRef } from "react";

interface HeldShare {
  id: number;
  status: string;
  hold_expires_at?: string | null;
}

const ASK_AGAIN_MS = 30_000;

/**
 * Calls `reload` when the first reserved share of a split runs out. Often no
 * event is sent then, so the amounts would stay old. While the share is still
 * listed (the clock of this device is ahead, or the read failed) it asks again.
 */
export function useReloadOnHoldExpiry(
  shares: readonly HeldShare[] | undefined,
  reload: () => void,
): void {
  const reloadRef = useRef(reload);
  reloadRef.current = reload;
  const holds = (shares ?? [])
    .filter((share) => share.status === "held" && share.hold_expires_at)
    .map((share) => Date.parse(share.hold_expires_at as string))
    .filter(Number.isFinite);
  const next = holds.length > 0 ? Math.min(...holds) : null;

  useEffect(() => {
    if (next === null) return;
    // A second later, so that the server sees it as over too.
    let timer = window.setTimeout(
      function ask() {
        reloadRef.current();
        timer = window.setTimeout(ask, ASK_AGAIN_MS);
      },
      Math.max(0, next - Date.now()) + 1000,
    );
    return () => window.clearTimeout(timer);
  }, [next]);
}
