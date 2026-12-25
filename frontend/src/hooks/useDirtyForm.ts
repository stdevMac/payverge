"use client";

import { useCallback, useMemo, useRef, useState } from "react";

/**
 * Form value after a save: what the server stored, except the fields the
 * operator changed again while the request ran. Those stay as typed, and differ
 * from the baseline, so they are still unsaved.
 */
export function keepNewerEdits<T extends object>(sent: T, current: T, saved: T): T {
  const next = { ...saved };
  for (const key of Object.keys(current) as (keyof T)[]) {
    if (current[key] !== sent[key]) next[key] = current[key];
  }
  return next;
}

/**
 * The fields to send in a save: those that differ from what was loaded or last
 * saved, so a window left open cannot undo a change made in another one.
 * `resend` names fields of a save that failed: it may have reached the server,
 * so they go along again, even if put back since.
 */
export function changedFields<T extends object>(
  current: T,
  saved: T,
  resend: readonly string[] = [],
): Partial<T> {
  return Object.fromEntries(
    Object.entries(current).filter(
      ([field, value]) =>
        resend.includes(field) ||
        JSON.stringify(value) !== JSON.stringify(saved[field as keyof T]),
    ),
  ) as Partial<T>;
}

/**
 * Deep-compare form state against a loaded baseline.
 *
 * Not dirty until a baseline has been captured — mirrors the
 * CurrencySettings "not dirty until loaded" guard so a form never lights
 * Save against placeholder defaults during the first fetch.
 *
 * @param current live form value (object/array/primitive). Compared via
 *   `JSON.stringify` so nested edits register without reference equality.
 * @returns `dirty`, plus `markClean` / `clearBaseline` to re-baseline after
 *   load/save or to return to the not-loaded state.
 *
 * Prefer `markClean(snapshot)` when calling immediately after a `setState` —
 * React has not re-rendered yet, so the closed-over `current` may still be
 * the previous value. `markClean` itself is referentially stable so it is
 * safe to put in load-effect dependency arrays.
 */
export function useDirtyForm<T>(current: T): {
  dirty: boolean;
  markClean: (snapshot?: T) => void;
  clearBaseline: () => void;
} {
  const [baseline, setBaseline] = useState<string | null>(null);
  const currentRef = useRef(current);
  currentRef.current = current;

  const dirty = useMemo(() => {
    if (baseline === null) return false;
    return JSON.stringify(current) !== baseline;
  }, [baseline, current]);

  const markClean = useCallback((snapshot?: T) => {
    const value = snapshot !== undefined ? snapshot : currentRef.current;
    setBaseline(JSON.stringify(value));
  }, []);

  const clearBaseline = useCallback(() => {
    setBaseline(null);
  }, []);

  return { dirty, markClean, clearBaseline };
}
