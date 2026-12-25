"use client";

import { useSyncExternalStore } from "react";
import type { SetupStatusResponse } from "@/api/onboarding";

/**
 * The last setup status this tab loaded. The guide writes it; the overview and
 * the phone navigation read it, so they cannot disagree about the next step.
 */
const cacheKey = (id: number) => `payverge_hub_status_${id}`;
const parsed = new Map<
  number,
  { raw: string; status: SetupStatusResponse | null }
>();
const listeners = new Set<() => void>();

export function readSetupStatus(
  businessId: number,
): SetupStatusResponse | null {
  if (typeof window === "undefined") return null;
  let raw: string | null = null;
  try {
    raw = window.sessionStorage.getItem(cacheKey(businessId));
  } catch {
    return null;
  }
  if (!raw) return null;
  const known = parsed.get(businessId);
  if (known?.raw === raw) return known.status;
  let status: SetupStatusResponse | null = null;
  try {
    const value = JSON.parse(raw) as SetupStatusResponse | null;
    if (value?.steps) status = value;
  } catch {
    // Unreadable entry: same as not knowing.
  }
  parsed.set(businessId, { raw, status });
  return status;
}

export function publishSetupStatus(
  businessId: number,
  status: SetupStatusResponse,
): void {
  try {
    window.sessionStorage.setItem(cacheKey(businessId), JSON.stringify(status));
  } catch {
    // Storage is full or blocked; the guide still has its own copy.
  }
  listeners.forEach((listener) => listener());
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** Null means unknown: not loaded yet, or the load failed. */
export function useSetupStatus(
  businessId: number | undefined,
): SetupStatusResponse | null {
  return useSyncExternalStore(
    subscribe,
    () => (businessId ? readSetupStatus(businessId) : null),
    () => null,
  );
}
