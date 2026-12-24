"use client";

import { useEffect } from "react";
import { useToast } from "@/contexts/ToastContext";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";

const LEGACY_QUEUE_PREFIX = "payverge:mutation-queue:";

/**
 * Up to 1.0.3 the dashboard stored changes made offline in localStorage, one
 * list per user, and sent them on reconnect. Deletes every list without sending
 * anything and returns how many changes were still waiting.
 */
function discardLegacyOfflineQueues(): number {
  let discarded = 0;
  try {
    const keys = Object.keys(window.localStorage).filter((key) =>
      key.startsWith(LEGACY_QUEUE_PREFIX),
    );
    for (const key of keys) {
      const raw = window.localStorage.getItem(key);
      window.localStorage.removeItem(key);
      try {
        const entries: unknown = JSON.parse(raw ?? "[]");
        if (Array.isArray(entries)) discarded += entries.length;
      } catch {
        // Unreadable, so it could not have been sent either.
      }
    }
  } catch {
    // Storage is blocked: 1.0.3 could not have stored anything here.
  }
  return discarded;
}

/** Tells staff once that changes 1.0.3 promised to send later were not sent. */
export function LegacyOfflineQueueNotice() {
  const { showWarning } = useToast();
  const { locale } = useSimpleLocale();

  useEffect(() => {
    const count = discardLegacyOfflineQueues();
    if (count === 0) return;
    const text = (key: string) =>
      String(
        getTranslation(`businessDashboard.connectivity.${key}`, locale),
      ).replace("{count}", String(count));
    // Stays until dismissed.
    showWarning(text("legacyQueueTitle"), text("legacyQueueBody"), 0);
  }, [locale, showWarning]);

  return null;
}
