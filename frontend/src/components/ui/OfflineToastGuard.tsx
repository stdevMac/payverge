"use client";

import { useLayoutEffect } from "react";
import toast, { useToasterStore } from "react-hot-toast";
import { OFFLINE_TOAST_ID } from "@/api/tools/instance";

// Callers report the failure right after the API client rejects.
const SAME_FAILURE_MS = 500;

/**
 * Keeps an offline failure to one message. The API client says that the device
 * is offline and nothing was saved; the generic "could not save" toast that the
 * caller adds for the same request is dropped.
 */
export function OfflineToastGuard() {
  const { toasts } = useToasterStore();

  useLayoutEffect(() => {
    const offline = toasts.find((item) => item.id === OFFLINE_TOAST_ID);
    if (!offline) return;
    for (const item of toasts) {
      const delay = item.createdAt - offline.createdAt;
      if (
        item.id !== offline.id &&
        item.type === "error" &&
        delay >= 0 &&
        delay < SAME_FAILURE_MS
      ) {
        toast.remove(item.id);
      }
    }
  }, [toasts]);

  return null;
}
