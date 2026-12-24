"use client";

import { useCallback, useRef } from "react";

/**
 * Pressing a button on an order board moves its card away at once, so the
 * second tap of a double tap lands on the next order. The returned function
 * says whether a press counts: false within `ms` of the last one that did.
 */
export function useTapGuard(ms = 500): () => boolean {
  const lastRef = useRef(-Infinity);
  return useCallback(() => {
    const now = performance.now();
    if (now - lastRef.current < ms) return false;
    lastRef.current = now;
    return true;
  }, [ms]);
}
