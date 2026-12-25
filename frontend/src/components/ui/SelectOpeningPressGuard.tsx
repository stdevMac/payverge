"use client";

import { useEffect } from "react";

/** While present on <html>, option lists take no pointer (see globals.css). */
export const OPENING_PRESS_ATTRIBUTE = "data-select-opening";
/** Longer than this is a press-and-drag to an option, as in a native select. */
const HOLD_MS = 300;

/**
 * A Select opens when the mouse goes down. A long list is drawn over the trigger
 * for a moment before it finds its place, so a very short click was released on
 * an option and chose it. Lists therefore ignore the pointer until the press
 * that opened them has ended. Mounted once, for every Select of the app.
 */
export function SelectOpeningPressGuard() {
  useEffect(() => {
    const root = document.documentElement;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const endAfter = (ms: number) => {
      clearTimeout(timer);
      timer = setTimeout(
        () => root.removeAttribute(OPENING_PRESS_ATTRIBUTE),
        ms,
      );
    };
    const onDown = (event: Event) => {
      const target = event.target;
      if (
        target instanceof Element &&
        target.closest('[aria-haspopup="listbox"]')
      ) {
        root.setAttribute(OPENING_PRESS_ATTRIBUTE, "");
        endAfter(HOLD_MS);
      }
    };
    // After the mouseup and click of the same press.
    const onUp = () => {
      if (root.hasAttribute(OPENING_PRESS_ATTRIBUTE)) endAfter(0);
    };
    document.addEventListener("pointerdown", onDown, true);
    document.addEventListener("pointerup", onUp, true);
    document.addEventListener("pointercancel", onUp, true);
    return () => {
      clearTimeout(timer);
      root.removeAttribute(OPENING_PRESS_ATTRIBUTE);
      document.removeEventListener("pointerdown", onDown, true);
      document.removeEventListener("pointerup", onUp, true);
      document.removeEventListener("pointercancel", onUp, true);
    };
  }, []);
  return null;
}
