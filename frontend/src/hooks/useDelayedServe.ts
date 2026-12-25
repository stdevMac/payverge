"use client";

import { useCallback, useEffect, useRef, useState } from "react";

/** How long a served order waits on the board before it is really closed. */
export const SERVE_HOLD_MS = 5000;
/** Undo appears where Serve was, so the second tap of a double tap is ignored. */
const DOUBLE_TAP_MS = 500;

/**
 * Serving an order ends it and cannot be taken back, so "Served" is held for a
 * few seconds on this screen first. `undo` drops it; otherwise `send` runs once
 * the wait is over, or at once when the board is closed.
 */
export function useDelayedServe(
  send: (orderId: number) => void,
  holdMs = SERVE_HOLD_MS,
  /** Sends while the page is reloaded or closed; must outlive the page. */
  sendOnExit: (orderId: number) => void = send,
) {
  const [servingIds, setServingIds] = useState<ReadonlySet<number>>(
    () => new Set(),
  );
  const pendingRef = useRef(
    new Map<number, { timer: ReturnType<typeof setTimeout>; at: number }>(),
  );
  const sendRef = useRef(send);
  const sendOnExitRef = useRef(sendOnExit);
  useEffect(() => {
    sendRef.current = send;
    sendOnExitRef.current = sendOnExit;
  }, [send, sendOnExit]);

  const drop = useCallback((orderId: number) => {
    pendingRef.current.delete(orderId);
    setServingIds((previous) => {
      const next = new Set(previous);
      next.delete(orderId);
      return next;
    });
  }, []);

  const serve = useCallback(
    (orderId: number) => {
      if (pendingRef.current.has(orderId)) return;
      const timer = setTimeout(() => {
        drop(orderId);
        sendRef.current(orderId);
      }, holdMs);
      pendingRef.current.set(orderId, { timer, at: Date.now() });
      setServingIds((previous) => new Set(previous).add(orderId));
    },
    [drop, holdMs],
  );

  const undo = useCallback(
    (orderId: number) => {
      const held = pendingRef.current.get(orderId);
      if (!held || Date.now() - held.at < DOUBLE_TAP_MS) return;
      clearTimeout(held.timer);
      drop(orderId);
    },
    [drop],
  );

  useEffect(() => {
    const pending = pendingRef.current;
    // A reload or a closed tab runs no React cleanup.
    const onPageHide = () => {
      pending.forEach(({ timer }, orderId) => {
        clearTimeout(timer);
        sendOnExitRef.current(orderId);
      });
      pending.clear();
      setServingIds(new Set());
    };
    window.addEventListener("pagehide", onPageHide);
    return () => {
      window.removeEventListener("pagehide", onPageHide);
      pending.forEach(({ timer }, orderId) => {
        clearTimeout(timer);
        sendRef.current(orderId);
      });
      pending.clear();
    };
  }, []);

  return { servingIds, serve, undo };
}
