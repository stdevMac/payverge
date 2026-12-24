"use client";

import { useMemo } from "react";
import { useQueries } from "@tanstack/react-query";
import { analyticsApi, type Timeseries } from "@/api/analytics";
import { queryKeys } from "@/api/queryKeys";
import { completedServiceDays, type VenueDay } from "@/utils/businessTime";
import {
  mergeTimeseriesByCurrency,
  type CombinedCurrencySeries,
} from "@/components/dashboard/mergeTimeseries";

interface UseCombinedAnalyticsTimeseriesResult {
  seriesByCurrency: CombinedCurrencySeries[];
  loading: boolean;
  error: string | null;
  /** Venues whose sales are not in the chart because their request failed. */
  missingIds: number[];
  retryMissing: () => void;
}

export function useCombinedAnalyticsTimeseries(
  businesses: Array<{ id: number; default_currency?: string } & VenueDay>,
  opts: { days: number; enabled?: boolean },
): UseCombinedAnalyticsTimeseriesResult {
  const { days, enabled = true } = opts;
  const shouldFetch = enabled && businesses.length > 0;

  const queries = useQueries({
    queries: businesses.map((business) => {
      const cacheKey = String(business.id);
      const { from, to } = completedServiceDays(days, business);
      return {
        queryKey: [
          ...queryKeys.business.analytics(cacheKey),
          "timeseries",
          { from, to, bucket: "day" },
        ],
        queryFn: () =>
          analyticsApi.getTimeseries(cacheKey, { from, to, bucket: "day" }),
        enabled: shouldFetch,
        staleTime: 5 * 60 * 1000,
      };
    }),
  });

  const seriesByCurrency = useMemo(() => {
    const entries = businesses.map((business, index) => ({
      currency: business.default_currency || "USD",
      series: (queries[index]?.data ?? null) as Timeseries | null,
    }));
    return mergeTimeseriesByCurrency(entries);
  }, [businesses, queries]);

  const loading = shouldFetch && queries.some((query) => query.isLoading);
  const error =
    shouldFetch && queries.length > 0 && queries.every((query) => query.error)
      ? (queries[0].error as Error).message
      : null;

  // A failed refresh keeps the venue's last data, and that is still in the chart.
  const missing = shouldFetch
    ? queries.flatMap((query, index) =>
        query.isError && !query.data
          ? [{ id: businesses[index].id, refetch: query.refetch }]
          : [],
      )
    : [];

  return {
    seriesByCurrency,
    loading,
    error,
    missingIds: missing.map((venue) => venue.id),
    retryMissing: () => missing.forEach((venue) => void venue.refetch()),
  };
}
