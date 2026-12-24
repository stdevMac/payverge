import { useCallback, useRef, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQueryClient,
  type InfiniteData,
  type QueryClient,
} from "@tanstack/react-query";
import {
  getMarketingActivity,
  recordMarketingActivity,
  restoreMarketingActivity,
  type CampaignSuggestion,
  type MarketingActivity,
  type MarketingActivityFilters,
  type MarketingActivityPage,
  type RecordMarketingActivityRequest,
} from "@/api/marketing";

const PER_PAGE = 20;

type ActivityInfiniteData = InfiniteData<
  MarketingActivityPage,
  number
>;

function marketingActivityKey(
  id: string,
  filters: Pick<
    MarketingActivityFilters,
    "status" | "play" | "from" | "to" | "handled_from"
  >,
  perPage: number = PER_PAGE,
) {
  return [
    "business",
    id,
    "marketing",
    "activity",
    filters.status ?? "",
    filters.play ?? "",
    filters.from ?? "",
    filters.to ?? "",
    filters.handled_from ?? "",
    perPage,
  ] as const;
}

/** Prefix for every activity infinite-query for a business (all filter combos). */
export function marketingActivityKeyPrefix(id: string) {
  return ["business", id, "marketing", "activity"] as const;
}

function isActivityInfiniteData(
  data: unknown,
): data is ActivityInfiniteData {
  return (
    !!data &&
    typeof data === "object" &&
    Array.isArray((data as ActivityInfiniteData).pages)
  );
}

/**
 * Bring every cached activity list in line with one recorded row, without
 * refetching the family. Each list is judged by its own filters: the row is
 * updated, added or removed, and the total follows.
 *
 * A list whose cached pages cannot settle the question is refetched on its own:
 * date bounds are venue days the client does not resolve, and a row missing from
 * a partly loaded list may already be counted in its total.
 */
function patchActivityCachesWithRecord(
  qc: QueryClient,
  businessId: string,
  activity: MarketingActivity,
): void {
  const isSameRow = (row: MarketingActivity) =>
    row.suggestion_id === activity.suggestion_id || row.id === activity.id;

  for (const [queryKey, current] of qc.getQueriesData<ActivityInfiniteData>({
    queryKey: marketingActivityKeyPrefix(businessId),
  })) {
    if (!isActivityInfiniteData(current) || current.pages.length === 0) {
      continue;
    }
    const [, , , , status, play, from, to, handledFrom] =
      queryKey as ReturnType<typeof marketingActivityKey>;
    const belongs =
      (!status || status === activity.status) &&
      (!play || play === activity.play) &&
      (!handledFrom ||
        activity.status === "posted" ||
        activity.status === "dismissed");
    const cachedRows = current.pages.flatMap((page) => page.activity);
    const isCached = cachedRows.some(isSameRow);
    if (!isCached && !belongs) continue;
    if (
      !isCached &&
      (from || to || cachedRows.length < current.pages[0].total)
    ) {
      void qc.invalidateQueries({ queryKey, exact: true });
      continue;
    }

    const totalChange = isCached ? (belongs ? 0 : -1) : 1;
    qc.setQueriesData<ActivityInfiniteData>(
      { queryKey, exact: true },
      {
        ...current,
        pages: current.pages.map((page, index) => ({
          ...page,
          total: Math.max(0, page.total + totalChange),
          activity: isCached
            ? belongs
              ? page.activity.map((row) =>
                  isSameRow(row) ? { ...row, ...activity } : row,
                )
              : page.activity.filter((row) => !isSameRow(row))
            : index === 0
              ? [activity, ...page.activity]
              : page.activity,
        })),
      },
    );
  }
}

/**
 * Apply a successful restore: a previously posted row goes back to posted, a
 * pure dismissal is deleted server-side and leaves every list.
 */
function patchActivityCachesWithRestore(
  qc: QueryClient,
  businessId: string,
  suggestionId: string,
): void {
  const queryKey = marketingActivityKeyPrefix(businessId);
  const row = qc
    .getQueriesData<ActivityInfiniteData>({ queryKey })
    .flatMap(([, data]) =>
      isActivityInfiniteData(data) ? data.pages.flatMap((p) => p.activity) : [],
    )
    .find((candidate) => candidate.suggestion_id === suggestionId);
  if (row?.status !== "dismissed") return;

  if (row.posted_at) {
    patchActivityCachesWithRecord(qc, businessId, {
      ...row,
      status: "posted",
      dismissed_at: undefined,
    });
    return;
  }

  qc.setQueriesData<ActivityInfiniteData>({ queryKey }, (current) => {
    if (
      !isActivityInfiniteData(current) ||
      !current.pages.some((page) =>
        page.activity.some((r) => r.suggestion_id === suggestionId),
      )
    ) {
      return current;
    }
    return {
      ...current,
      pages: current.pages.map((page) => ({
        ...page,
        activity: page.activity.filter((r) => r.suggestion_id !== suggestionId),
        total: Math.max(0, page.total - 1),
      })),
    };
  });
}

export function useMarketingActivity(
  businessId: number | string | undefined,
  filters: Pick<
    MarketingActivityFilters,
    "status" | "play" | "from" | "to" | "handled_from"
  >,
  enabled = true,
  perPage: number = PER_PAGE,
) {
  const id = businessId == null ? "" : String(businessId);
  const pageSize = perPage > 0 ? perPage : PER_PAGE;
  const query = useInfiniteQuery({
    queryKey: marketingActivityKey(id, filters, pageSize),
    queryFn: ({ pageParam = 1 }) =>
      getMarketingActivity(id, {
        ...filters,
        page: pageParam,
        per_page: pageSize,
      }),
    initialPageParam: 1,
    getNextPageParam: (lastPage) => {
      const loaded = lastPage.page * lastPage.per_page;
      return loaded < lastPage.total ? lastPage.page + 1 : undefined;
    },
    enabled: !!id && enabled,
    staleTime: 30_000,
  });

  const items: MarketingActivity[] = (query.data?.pages ?? []).flatMap(
    (p) => p.activity,
  );
  const total = query.data?.pages?.[0]?.total ?? 0;

  return {
    items,
    total,
    loading: query.isLoading,
    loadingMore: query.isFetchingNextPage,
    error: query.error ? (query.error as Error).message : null,
    hasMore: !!query.hasNextPage,
    loadMore: async () => {
      await query.fetchNextPage();
    },
    refetch: async () => {
      await query.refetch();
    },
  };
}

type RecordVars = RecordMarketingActivityRequest;

/**
 * Mutations that record post/dismiss and restore, patching activity caches in
 * place (no full infinite-query refetch storm).
 *
 * Ownership of the optimistic "locally hidden" set lives here so the rollback
 * on a failed record lives right next to the mutation that hid the card. A
 * failed POST removes the id from the hidden set (the card reappears in the
 * live feed) and calls `onRecordError` so the caller can surface a toast.
 */
export function useMarketingActivityMutations(
  businessId: number | string | undefined,
  onRecordError?: (vars: RecordVars, error: unknown) => void,
  refreshSuggestions?: () => Promise<CampaignSuggestion[]>,
) {
  const id = businessId == null ? "" : String(businessId);
  const qc = useQueryClient();

  // Dismissed exclusion is server-side; a local hidden set gives immediate UX
  // on dismiss/post before the cache patch, and is the thing we roll back on error.
  const [locallyHidden, setLocallyHidden] = useState<Set<string>>(new Set());
  const confirmedRestores = useRef<Set<string>>(new Set());
  const unhide = useCallback((suggestionId: string) => {
    setLocallyHidden((prev) => {
      if (!prev.has(suggestionId)) return prev;
      const next = new Set(prev);
      next.delete(suggestionId);
      return next;
    });
  }, []);

  const record = useMutation({
    mutationFn: (vars: RecordVars) => recordMarketingActivity(id, vars),
    onMutate: (vars: RecordVars) => {
      // Optimistically hide the card the moment the mutation starts.
      setLocallyHidden((prev) => {
        if (prev.has(vars.suggestion.id)) return prev;
        return new Set(prev).add(vars.suggestion.id);
      });
    },
    onSuccess: (activity) => {
      if (activity) {
        patchActivityCachesWithRecord(qc, id, activity);
      }
      // Suggestions feed still needs a refresh (server-side exclusion set).
      void qc.invalidateQueries({
        queryKey: ["business", id, "marketing", "suggestions"],
      });
    },
    onError: (error, vars) => {
      // Roll back the optimistic hide so the card returns to the live feed
      // instead of silently vanishing (and reappearing after the next refetch
      // without ever reaching the Library).
      unhide(vars.suggestion.id);
      onRecordError?.(vars, error);
    },
  });
  const restore = useMutation({
    mutationFn: async (suggestionId: string) => {
      let restored = confirmedRestores.current.has(suggestionId);
      if (!restored) {
        restored = await restoreMarketingActivity(id, suggestionId);
        if (restored) confirmedRestores.current.add(suggestionId);
      }

      const suggestions = refreshSuggestions
        ? await refreshSuggestions()
        : await qc
            .invalidateQueries({
              queryKey: ["business", id, "marketing", "suggestions"],
            })
            .then(() => [] as CampaignSuggestion[]);
      const visible =
        restored &&
        suggestions.some((suggestion) => suggestion.id === suggestionId);

      // A successful authoritative response is terminal for the confirmation,
      // whether the suggestion is visible or excluded by another lifecycle
      // rule. A rejected refresh intentionally leaves it in place so retry can
      // reconcile without depending on a second successful restore request.
      confirmedRestores.current.delete(suggestionId);

      // The restore endpoint can legitimately be a no-op, and a restored
      // activity can remain excluded by another lifecycle rule (for example,
      // a prior post cooldown). Only the fresh, unfiltered suggestion response
      // is authoritative enough to reverse the local hide.
      if (visible) unhide(suggestionId);

      // Targeted cache patch — no full activity family invalidation.
      if (restored) {
        patchActivityCachesWithRestore(qc, id, suggestionId);
      }

      return { restored, visible };
    },
  });
  return { record, restore, locallyHidden, unhide };
}
