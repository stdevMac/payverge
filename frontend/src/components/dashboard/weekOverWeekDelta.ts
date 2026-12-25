// src/components/dashboard/weekOverWeekDelta.ts
//
// Week-over-week delta from a daily analytics series. The dashboard overview's
// tips / avg-ticket tiles show a "% vs prior 7 days" figure computed CLIENT-SIDE
// from the fetched timeseries (there is no per-metric growth_rate on the
// dashboard summary the way RevenuePanel gets one from the sales endpoint).
//
// Windows: last7 = final 7 daily buckets; prior7 = the 7 immediately before.
// Needs >= 14 buckets. A zero prior-window sum yields null (no meaningful
// percent, avoids Infinity), and so does an under-length series.
import type { TimeseriesBucket } from "@/api/analytics";

const WINDOW = 7;

export function weekOverWeekDelta(
  buckets: readonly TimeseriesBucket[],
  select: (bucket: TimeseriesBucket) => number,
): number | null {
  return windowDelta(buckets, (window) => sum(window, select));
}

/**
 * The same comparison for the average ticket: each window's revenue over its bills.
 * Adding up daily averages would read a closed day as a drop.
 */
export function averageTicketWeekOverWeekDelta(
  buckets: readonly TimeseriesBucket[],
): number | null {
  return windowDelta(buckets, (window) => {
    const bills = sum(window, (b) => b.bills);
    return bills > 0 ? sum(window, (b) => b.revenue as number) / bills : null;
  });
}

/** The last 7 days of the series: the first half of the comparison above. */
export function lastWeek(
  buckets: readonly TimeseriesBucket[],
): { tips: number; averageTicket: number } | null {
  if (buckets.length === 0) return null;
  const week = buckets.slice(-WINDOW);
  const bills = sum(week, (b) => b.bills);
  return {
    tips: sum(week, (b) => b.tips as number),
    averageTicket:
      bills > 0 ? sum(week, (b) => b.revenue as number) / bills : 0,
  };
}

function sum(
  window: readonly TimeseriesBucket[],
  select: (bucket: TimeseriesBucket) => number,
): number {
  return window.reduce((acc, b) => acc + (select(b) || 0), 0);
}

function windowDelta(
  buckets: readonly TimeseriesBucket[],
  measure: (window: readonly TimeseriesBucket[]) => number | null,
): number | null {
  if (!buckets || buckets.length < WINDOW * 2) return null;

  const last7 = measure(buckets.slice(buckets.length - WINDOW));
  const prior7 = measure(
    buckets.slice(buckets.length - WINDOW * 2, buckets.length - WINDOW),
  );
  if (last7 === null || !prior7) return null;

  return ((last7 - prior7) / prior7) * 100;
}
