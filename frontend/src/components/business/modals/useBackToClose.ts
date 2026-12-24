import { useEffect, useRef } from "react";

const MARK = "payvergeModal";
let removal: ReturnType<typeof setTimeout> | null = null;
let isRemoving = false;
let ownEvent: Event | null = null;

const isOnMark = () =>
  Boolean((window.history.state as Record<string, unknown> | null)?.[MARK]);

/** Steps off the entry of a closed dialog without acting as a Back press. */
function removeEntry(): void {
  isRemoving = true;
  window.addEventListener(
    "popstate",
    (event) => {
      isRemoving = false;
      ownEvent = event;
    },
    { once: true },
  );
  window.history.back();
}

/**
 * Makes the browser's Back button act on an open dialog instead of leaving the
 * page under it. An extra history entry with the same address takes the Back
 * press; it is removed again when the dialog closes any other way.
 */
export function useBackToClose(isOpen: boolean, onBack: () => void): void {
  const latest = useRef(onBack);
  useEffect(() => {
    latest.current = onBack;
  });

  useEffect(() => {
    if (!isOpen) return;
    // A dialog that follows another one takes over its entry.
    if (removal) clearTimeout(removal);
    removal = null;
    const mark = () => {
      if (!isOnMark()) window.history.pushState({ [MARK]: true }, "");
    };
    mark();
    const onPopState = (event: Event) => {
      // Put it back first: the dialog may stay open to ask about unsaved text.
      mark();
      if (isRemoving || event === ownEvent) return;
      latest.current();
    };
    window.addEventListener("popstate", onPopState);
    return () => {
      window.removeEventListener("popstate", onPopState);
      removal = setTimeout(() => {
        removal = null;
        // After a move to another page the entry is no longer on top.
        if (typeof window !== "undefined" && isOnMark()) removeEntry();
      });
    };
  }, [isOpen]);
}
