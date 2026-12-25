// src/components/dashboard/weekOverWeekDelta.test.ts
import {
  averageTicketWeekOverWeekDelta,
  lastWeek,
  weekOverWeekDelta,
} from "./weekOverWeekDelta";
import type { TimeseriesBucket } from "@/api/analytics";
import { asDollars } from "@/types/money";

// Build N daily buckets; `values` fills the chosen field left-to-right
// (oldest → newest). Unused fields are zeroed.
function series(values: number[]): TimeseriesBucket[] {
  return values.map((v, i) => ({
    date: `2026-05-${String(i + 1).padStart(2, "0")}`,
    revenue: asDollars(v),
    tips: asDollars(v),
    bills: 0,
    transactions: 0,
    average_ticket: asDollars(v),
  }));
}

describe("weekOverWeekDelta", () => {
  it("computes +10% when the last 7 sum is 10% above the prior 7", () => {
    // prior7 (indices 0-6) each 100 → 700; last7 (indices 7-13) each 110 → 770.
    const buckets = series([100, 100, 100, 100, 100, 100, 100, 110, 110, 110, 110, 110, 110, 110]);
    const delta = weekOverWeekDelta(buckets, (b) => b.revenue as number);
    expect(delta).not.toBeNull();
    expect(delta!).toBeCloseTo(10, 5);
  });

  it("computes a negative delta when the last 7 sum is below the prior 7", () => {
    // prior7 = 700, last7 = 630 → -10%.
    const buckets = series([100, 100, 100, 100, 100, 100, 100, 90, 90, 90, 90, 90, 90, 90]);
    const delta = weekOverWeekDelta(buckets, (b) => b.tips as number);
    expect(delta!).toBeCloseTo(-10, 5);
  });

  it("uses only the trailing 14 buckets when the series is longer", () => {
    // 21 buckets: first 7 are noise (999). prior7 = indices 7-13 (all 100 → 700),
    // last7 = indices 14-20 (all 120 → 840) → +20%.
    const buckets = series([
      999, 999, 999, 999, 999, 999, 999,
      100, 100, 100, 100, 100, 100, 100,
      120, 120, 120, 120, 120, 120, 120,
    ]);
    const delta = weekOverWeekDelta(buckets, (b) => b.revenue as number);
    expect(delta!).toBeCloseTo(20, 5);
  });

  it("returns null when there are fewer than 14 buckets", () => {
    expect(weekOverWeekDelta(series([1, 2, 3]), (b) => b.revenue as number)).toBeNull();
  });

  it("returns null when the prior 7 sum is zero (avoids divide-by-zero)", () => {
    // prior7 all zero, last7 all 50 → would be +Infinity%; suppress instead.
    const buckets = series([0, 0, 0, 0, 0, 0, 0, 50, 50, 50, 50, 50, 50, 50]);
    expect(weekOverWeekDelta(buckets, (b) => b.revenue as number)).toBeNull();
  });
});

describe("averageTicketWeekOverWeekDelta", () => {
  // Every open day takes `bills` checks of `ticket` each; null is a closed day.
  const days = (values: ([number, number] | null)[]): TimeseriesBucket[] =>
    series(values.map(() => 0)).map((bucket, i) => {
      const [bills, ticket] = values[i] ?? [0, 0];
      return {
        ...bucket,
        bills,
        revenue: asDollars(bills * ticket),
        average_ticket: asDollars(ticket),
      };
    });
  const week = (day: [number, number]) => Array(7).fill(day);

  it("does not read closed days as a lower ticket", () => {
    const lastWeek = [...Array(5).fill([10, 40]), null, null];
    expect(
      averageTicketWeekOverWeekDelta(days([...week([10, 40]), ...lastWeek])),
    ).toBeCloseTo(0, 5);
  });

  it("weighs days by their bills", () => {
    // 1 bill of 100 and 60 of 40 is a ticket of 40.98, not the 48.57 daily mean.
    const lastWeek = [[1, 100], ...Array(6).fill([10, 40])];
    expect(
      averageTicketWeekOverWeekDelta(
        days([...week([10, 40]), ...lastWeek] as [number, number][]),
      ),
    ).toBeCloseTo(2.459, 2);
  });

  it("returns null when either window has no bills or the series is short", () => {
    const closed = Array(7).fill(null);
    expect(averageTicketWeekOverWeekDelta(days([...closed, ...week([1, 40])]))).toBeNull();
    expect(averageTicketWeekOverWeekDelta(days([...week([1, 40]), ...closed]))).toBeNull();
    expect(averageTicketWeekOverWeekDelta(days(week([1, 40])))).toBeNull();
  });
});

describe("lastWeek", () => {
  it("adds up the 7 days that the change is measured on", () => {
    const buckets = series([500, 1, 2, 3, 4, 5, 6, 56]);
    expect(lastWeek(buckets)?.tips).toBe(77);
  });

  it("divides revenue by bills, and has no value without a series", () => {
    const buckets = series([30, 10]).map((b) => ({ ...b, bills: 2 }));
    expect(lastWeek(buckets)?.averageTicket).toBe(10);
    expect(lastWeek([])).toBeNull();
  });
});
