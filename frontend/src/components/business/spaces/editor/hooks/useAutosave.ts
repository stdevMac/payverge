"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  spacesApi,
  type LayoutDocument,
  type PutDraftResponse,
} from "@/api/spaces";
import type { AutosaveStatus } from "../types";

const DEBOUNCE_MS = 800;

export interface UseAutosaveOptions {
  businessId: number;
  spaceId: number;
  /** Draft revision expected by the server (optimistic concurrency). */
  draftRevision: number;
  onRevisionChange: (revision: number) => void;
  /** Serialize current editor document to API layout. */
  getLayout: () => LayoutDocument;
  /** Bumps when local document changes and should be saved. */
  dirtyToken: number;
  enabled?: boolean;
}

export function useAutosave({
  businessId,
  spaceId,
  draftRevision,
  onRevisionChange,
  getLayout,
  dirtyToken,
  enabled = true,
}: UseAutosaveOptions) {
  const [status, setStatus] = useState<AutosaveStatus>("idle");
  const [lastError, setLastError] = useState<string | null>(null);
  const [lastSavedAt, setLastSavedAt] = useState<number | null>(null);
  const revisionRef = useRef(draftRevision);
  revisionRef.current = draftRevision;
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const savingRef = useRef<Promise<PutDraftResponse | null> | null>(null);
  const pendingRef = useRef(false);
  const lastSavedToken = useRef(dirtyToken);
  const dirtyTokenRef = useRef(dirtyToken);
  dirtyTokenRef.current = dirtyToken;
  const saveNowRef = useRef<() => Promise<PutDraftResponse | null>>(async () => null);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (timerRef.current) {
        // The editor closed before the delayed save ran: send it now.
        clearTimeout(timerRef.current);
        timerRef.current = null;
        void saveNowRef.current();
      }
    };
  }, []);

  const putDraft = useCallback(async (): Promise<PutDraftResponse | null> => {
    const token = dirtyTokenRef.current;
    setStatus("saving");
    setLastError(null);
    try {
      const layout = getLayout();
      const res = await spacesApi.putLayoutDraft(businessId, spaceId, {
        expected_revision: revisionRef.current,
        layout,
      });
      lastSavedToken.current = token;
      revisionRef.current = res.draft_revision;
      if (!mountedRef.current) return res;
      onRevisionChange(res.draft_revision);
      setLastSavedAt(Date.now());
      setStatus("saved");
      return res;
    } catch (err: unknown) {
      if (!mountedRef.current) return null;
      const ax = err as {
        response?: { status?: number; data?: { code?: string; error?: string } };
        message?: string;
      };
      const code = ax?.response?.data?.code;
      if (code === "revision_conflict" || ax?.response?.status === 409) {
        setStatus("conflict");
        setLastError(code || "revision_conflict");
      } else if (typeof navigator !== "undefined" && !navigator.onLine) {
        setStatus("offline");
      } else {
        setStatus("failed");
        setLastError(
          ax?.response?.data?.error ||
            ax?.message ||
            "save_failed",
        );
      }
      return null;
    }
  }, [businessId, spaceId, getLayout, onRevisionChange]);

  const saveNow = useCallback(async (): Promise<PutDraftResponse | null> => {
    if (!enabled) return null;
    if (typeof navigator !== "undefined" && !navigator.onLine) {
      setStatus("offline");
      return null;
    }
    if (savingRef.current) {
      pendingRef.current = true;
      return null;
    }
    savingRef.current = putDraft().finally(() => {
      savingRef.current = null;
      // Also after the editor closed: the change made during this save is unsaved.
      if (pendingRef.current) {
        pendingRef.current = false;
        void saveNow();
      }
    });
    return savingRef.current;
  }, [enabled, putDraft]);
  saveNowRef.current = saveNow;

  /** Wait until no save is running. */
  const settle = useCallback(async () => {
    while (savingRef.current) await savingRef.current;
  }, []);

  /** Save what is still unsaved. False when that did not work. */
  const flush = useCallback(async (): Promise<boolean> => {
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = null;
    await settle();
    if (dirtyTokenRef.current === lastSavedToken.current) return true;
    return (await saveNowRef.current()) !== null;
  }, [settle]);

  // Debounced save when dirtyToken advances past last saved.
  useEffect(() => {
    if (!enabled) return;
    if (dirtyToken === lastSavedToken.current) return;
    if (dirtyToken === 0) return;
    setStatus((s) => (s === "conflict" ? s : "dirty"));
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      timerRef.current = null;
      void saveNow();
    }, DEBOUNCE_MS);
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
      timerRef.current = null;
    };
  }, [dirtyToken, enabled, saveNow]);

  useEffect(() => {
    const onOnline = () => {
      if (status === "offline" || status === "dirty") {
        void saveNow();
      }
    };
    const onOffline = () => setStatus("offline");
    window.addEventListener("online", onOnline);
    window.addEventListener("offline", onOffline);
    return () => {
      window.removeEventListener("online", onOnline);
      window.removeEventListener("offline", onOffline);
    };
  }, [saveNow, status]);

  const isDirty =
    dirtyToken !== lastSavedToken.current &&
    status !== "saved" &&
    status !== "idle";

  return {
    status,
    lastError,
    lastSavedAt,
    saveNow,
    isDirty,
    settle,
    flush,
    /** Freshest draft revision, also between two renders. */
    revisionRef,
    /** The server holds the document as of this token (default: now). */
    markClean: (token = dirtyTokenRef.current) => {
      lastSavedToken.current = token;
      setStatus(token === dirtyTokenRef.current ? "saved" : "dirty");
    },
  };
}
