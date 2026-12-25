"use client";

import { useCallback, useRef } from "react";

/**
 * Keeps a CSS variable on <html> equal to the height of an element, so that
 * other fixed bars and the end of the page can stay clear of it at any text
 * size. Returns the ref for the element. `fromHeight` turns the measured pixels
 * into the published ones.
 */
export function usePublishedHeight(
  cssVar: string,
  fromHeight: (height: number) => number = (height) => height,
) {
  const observer = useRef<ResizeObserver | null>(null);
  const fromHeightRef = useRef(fromHeight);
  fromHeightRef.current = fromHeight;

  return useCallback(
    (element: HTMLElement | null) => {
      observer.current?.disconnect();
      observer.current = null;
      const root = document.documentElement;
      if (!element) {
        root.style.removeProperty(cssVar);
        return;
      }
      const publish = () =>
        root.style.setProperty(
          cssVar,
          `${fromHeightRef.current(element.offsetHeight)}px`,
        );
      publish();
      if (typeof ResizeObserver === "undefined") return;
      observer.current = new ResizeObserver(publish);
      observer.current.observe(element);
    },
    [cssVar],
  );
}
