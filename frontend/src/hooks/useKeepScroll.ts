"use client";

import { useEffect } from "react";
import { safeSessionStorage } from "@/lib/safeStorage";

// The page the guest reached with the browser's Back or Forward button.
let wentBackTo: string | null = null;
if (typeof window !== "undefined") {
  const load = window.performance?.getEntriesByType?.("navigation")[0] as
    | PerformanceNavigationTiming
    | undefined;
  if (load?.type === "back_forward") wentBackTo = window.location.pathname;
  window.addEventListener("popstate", () => {
    wentBackTo = window.location.pathname;
  });
}

const GIVE_UP_MS = 3000;

/**
 * Remembers how far the page was scrolled and returns there once after Back.
 * The browser tries that itself, but on a page that loads its content it finds
 * a short page and stays at the top. `ready` says the content is on screen.
 */
export function useKeepScroll(storageKey: string, ready: boolean) {
  useEffect(() => {
    if (!ready) return;
    let position = window.scrollY;
    const save = () => {
      safeSessionStorage.setItem(storageKey, String(Math.round(position)));
    };
    const onScroll = () => {
      position = window.scrollY;
    };

    const target = Number(safeSessionStorage.getItem(storageKey)) || 0;
    const restore = wentBackTo === window.location.pathname && target > 0;
    wentBackTo = null;
    let frame = 0;
    const stop = () => window.cancelAnimationFrame(frame);
    if (restore) {
      // The guest is still going back until the content is tall enough.
      position = target;
      const deadline = Date.now() + GIVE_UP_MS;
      const tryScroll = () => {
        const room = document.documentElement.scrollHeight - window.innerHeight;
        if (room >= target || Date.now() > deadline) {
          window.scrollTo({
            top: Math.min(room, target),
            behavior: "instant",
          });
          return;
        }
        frame = window.requestAnimationFrame(tryScroll);
      };
      frame = window.requestAnimationFrame(tryScroll);
    }

    window.addEventListener("scroll", onScroll, { passive: true });
    // A finger on the screen decides for itself.
    window.addEventListener("touchstart", stop, { passive: true });
    window.addEventListener("wheel", stop, { passive: true });
    window.addEventListener("pagehide", save);
    return () => {
      stop();
      save();
      wentBackTo = null;
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("touchstart", stop);
      window.removeEventListener("wheel", stop);
      window.removeEventListener("pagehide", save);
    };
  }, [ready, storageKey]);
}
