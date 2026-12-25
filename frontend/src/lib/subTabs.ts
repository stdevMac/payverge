/**
 * One sub-tab URL convention for the operator dashboard.
 *
 * Every multi-panel tab deep-links via `?sub=<key>` only.
 *
 * Unknown keys never silently fall back: callers render a not-found state that
 * names the bad key so typos and stale links stay visible.
 */

"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { nextTabSearchParams } from "@/app/(shop)/business/[businessId]/dashboard/tabParams";

export const SUB_PARAM = "sub" as const;

type SubTabOk<T extends string> = {
  status: "ok";
  sub: T;
  /** True when the default is active but absent from the URL — write it so a shared link is reproducible. */
  needsDefaultInUrl: boolean;
};

type SubTabUnknown = {
  status: "unknown";
  badKey: string;
  param: typeof SUB_PARAM;
};

export type SubTabResult<T extends string> = SubTabOk<T> | SubTabUnknown;

export function isAllowedSub<T extends string>(
  value: string | null | undefined,
  allowed: readonly T[],
): value is T {
  return !!value && (allowed as readonly string[]).includes(value);
}

/**
 * Resolve the active sub-tab from the `sub` URL param.
 */
export function resolveSubTab<T extends string>(
  params: { sub: string | null },
  allowed: readonly T[],
  defaultSub: T,
  aliases?: Record<string, T>,
): SubTabResult<T> {
  const aliasOf = (
    raw: string | null,
  ): { value: string | null; from?: string } => {
    if (!raw || !aliases?.[raw]) return { value: raw };
    return { value: aliases[raw], from: raw };
  };
  const mappedSub = aliasOf(params.sub);
  const hasSub = mappedSub.value != null && mappedSub.value !== "";

  if (!hasSub) {
    return {
      status: "ok",
      sub: defaultSub,
      needsDefaultInUrl: true,
    };
  }

  if (isAllowedSub(mappedSub.value, allowed)) {
    return {
      status: "ok",
      sub: mappedSub.value,
      needsDefaultInUrl: Boolean(mappedSub.from),
    };
  }
  return { status: "unknown", badKey: params.sub as string, param: SUB_PARAM };
}

/**
 * Changes a section's own part of the address.
 *
 * The dashboard shows a section as soon as it is clicked, before the new
 * address has arrived, and keeps one for a moment after Back. In between,
 * `useSearchParams` belongs to the other section: writing from it would throw
 * the operator back there. `isOwnAddress` is false then; a write asked for by
 * the operator starts from this section's own address instead.
 */
export function useSectionAddress(tabKey: string): {
  isOwnAddress: boolean;
  writeAddress: (change: (params: URLSearchParams) => void) => void;
} {
  const searchParams = useSearchParams();
  const router = useRouter();
  const isOwnAddress = searchParams?.get("tab") === tabKey;

  const writeAddress = useCallback(
    (change: (params: URLSearchParams) => void) => {
      const current = new URLSearchParams(searchParams?.toString() ?? "");
      const next = isOwnAddress
        ? current
        : nextTabSearchParams(current, tabKey);
      change(next);
      // Not there yet: this write takes the place of the section change under
      // way, so it adds the history entry that change would have added.
      const navigate = isOwnAddress ? router.replace : router.push;
      navigate(`?${next.toString()}`, { scroll: false });
    },
    [isOwnAddress, router, searchParams, tabKey],
  );

  return { isOwnAddress, writeAddress };
}

/**
 * Client hook: read/write the `sub` param for a tab's allowed keys.
 * Pure resolve lives above so unit tests don't need next/navigation.
 */
export function useSubTab<T extends string>(
  tabKey: string,
  allowed: readonly T[],
  defaultSub: T,
): {
  sub: T | null;
  unknownSub: string | null;
  setSub: (next: T) => void;
} {
  const searchParams = useSearchParams();
  const { isOwnAddress, writeAddress } = useSectionAddress(tabKey);

  // Until the address is this section's own, its `sub` belongs to another one.
  const subRaw = isOwnAddress ? (searchParams?.get(SUB_PARAM) ?? null) : null;

  const resolved = useMemo(
    () => resolveSubTab({ sub: subRaw }, allowed, defaultSub),
    [subRaw, allowed, defaultSub],
  );

  // Optimistic selection so a click updates the panel before router.replace
  // lands (and so tests that mock replace without mutating searchParams still
  // observe the switch). Cleared whenever the URL-derived resolve changes.
  const [optimistic, setOptimistic] = useState<T | null>(null);
  useEffect(() => {
    setOptimistic(null);
  }, [subRaw]);

  // Write the default sub into the URL when it is absent.
  useEffect(() => {
    if (!isOwnAddress) return;
    if (resolved.status !== "ok") return;
    if (!resolved.needsDefaultInUrl) return;
    writeAddress((params) => params.set(SUB_PARAM, resolved.sub));
  }, [isOwnAddress, resolved, writeAddress]);

  const setSub = useCallback(
    (next: T) => {
      const current =
        optimistic ?? (resolved.status === "ok" ? resolved.sub : null);
      if (next === current && resolved.status === "ok") return;
      setOptimistic(next);
      writeAddress((params) => params.set(SUB_PARAM, next));
    },
    [optimistic, resolved, writeAddress],
  );

  if (resolved.status === "unknown" && optimistic == null) {
    return { sub: null, unknownSub: resolved.badKey, setSub };
  }
  const sub =
    optimistic ?? (resolved.status === "ok" ? resolved.sub : defaultSub);
  return { sub, unknownSub: null, setSub };
}
