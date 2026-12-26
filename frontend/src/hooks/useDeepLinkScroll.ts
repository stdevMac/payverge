"use client";

import { useEffect, useRef } from "react";

/** Reload and back/forward put the guest back where they were. */
function isRestoredVisit(): boolean {
  const [entry] = performance.getEntriesByType?.("navigation") ?? [];
  const type = (entry as PerformanceNavigationTiming | undefined)?.type;
  return type === "reload" || type === "back_forward";
}

/**
 * A link such as `/b/slug#menu` opens the menu tab under a hero that fills the
 * phone, so the page looks as if the link did nothing. Bring the tab into view
 * once, unless the guest has already scrolled or went to another tab.
 */
export function useDeepLinkScroll({
  tab,
  ready,
  enabled,
}: {
  /** The open tab, or null while the address has not been read yet. */
  tab: string | null;
  ready: boolean;
  enabled: boolean;
}) {
  const linkedTabRef = useRef<string | null>(null);
  const doneRef = useRef(false);

  useEffect(() => {
    if (!enabled || !tab || doneRef.current) return;
    linkedTabRef.current ??= tab;
    if (
      tab === "about" ||
      tab !== linkedTabRef.current ||
      window.scrollY > 0 ||
      isRestoredVisit()
    ) {
      doneRef.current = true;
      return;
    }
    if (!ready) return;
    doneRef.current = true;
    document.getElementById("tab-content")?.scrollIntoView({ block: "start" });
  }, [enabled, ready, tab]);
}
