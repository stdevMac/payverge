"use client";

import React, { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { timeclockApi, type TimeEntry } from "@/api/timeclock";
import { SkeletonList } from "@/components/ui/skeletons";
import { localDateKey } from "@/lib/localDate";
import { intlLocaleFor } from "@/utils/intlLocale";
import { rejectionReason } from "@/utils/timeEntryNote";
import StaffLoadError from "./StaffLoadError";
import { scheduleSettingsApi } from "@/api/scheduleSettings";
import {
  resolveWeekStartDay,
  weekDayKeys,
  weekStartKey,
} from "@/utils/scheduleWeek";

interface HoursHistoryLabels {
  title: string;
  subtitle: string;
  loading: string;
  empty: string;
  weekTotal: string;
  hoursUnit: string;
  statusPending: string;
  statusApproved: string;
  statusRejected: string;
}

interface HoursHistoryProps {
  businessId: string;
  labels: HoursHistoryLabels;
  locale: string;
}

function HoursHistory({ businessId, labels, locale }: HoursHistoryProps) {
  const to = useMemo(() => new Date(), []);
  const from = useMemo(() => new Date(Date.now() - 56 * 86400000), []);
  const fmt = localDateKey;
  const hours = (minutes: number) =>
    new Intl.NumberFormat(intlLocaleFor(locale), {
      minimumFractionDigits: 1,
      maximumFractionDigits: 1,
    }).format(minutes / 60);

  const hoursQuery = useQuery({
    queryKey: ["staff", "hours", businessId, fmt(from), fmt(to)],
    queryFn: () => timeclockApi.listMineRange(businessId, fmt(from), fmt(to)),
  });
  const { data, isLoading } = hoursQuery;
  // The venue's own week and clock, as on the schedule.
  const { data: settings, isLoading: settingsLoading } = useQuery({
    queryKey: ["schedule", businessId, "settings"],
    queryFn: () => scheduleSettingsApi.get(businessId),
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const timeZone = settings?.timezone || undefined;
  const weekStartDay = resolveWeekStartDay(settings?.week_start_day);

  const weeks = useMemo(() => {
    const byWeek = new Map<string, { entries: TimeEntry[]; minutes: number }>();
    for (const e of data ?? []) {
      const key = weekStartKey(new Date(e.clock_in_at), weekStartDay, timeZone);
      const bucket = byWeek.get(key) || { entries: [], minutes: 0 };
      bucket.entries.push(e);
      // Rejected hours do not count until a manager corrects and approves them.
      if (e.status !== "rejected") bucket.minutes += e.worked_minutes || 0;
      byWeek.set(key, bucket);
    }
    return Array.from(byWeek.entries()).sort((a, b) => (a[0] < b[0] ? 1 : -1));
  }, [data, timeZone, weekStartDay]);

  const weekLabel = (week: string) => {
    const days = weekDayKeys(week);
    const day = new Intl.DateTimeFormat(intlLocaleFor(locale), {
      month: "short",
      day: "numeric",
      timeZone: "UTC",
    });
    return `${day.format(new Date(days[0]))} – ${day.format(new Date(days[6]))}`;
  };

  return (
    <section aria-label={labels.title}>
      <header className="mb-3">
        <h2 className="text-lg font-semibold text-gray-900">{labels.title}</h2>
        <p className="text-sm text-gray-500">{labels.subtitle}</p>
      </header>
      {isLoading || settingsLoading ? (
        <SkeletonList rows={3} ariaLabel={labels.loading} />
      ) : hoursQuery.isError && !data ? (
        <StaffLoadError
          onRetry={() => void hoursQuery.refetch()}
          retrying={hoursQuery.isFetching}
        />
      ) : weeks.length === 0 ? (
        <p className="py-8 text-center text-sm text-gray-500">{labels.empty}</p>
      ) : (
        <div className="space-y-4">
          {weeks.map(([week, bucket]) => (
            <div key={week} className="rounded-2xl border border-gray-200 p-4">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-sm font-medium text-gray-900">
                  {weekLabel(week)}
                </span>
                <span className="text-sm text-gray-600">
                  {labels.weekTotal}: {hours(bucket.minutes)}
                  {labels.hoursUnit}
                </span>
              </div>
              <ul className="space-y-1">
                {bucket.entries.map((e) => (
                  <li
                    key={e.id}
                    className="flex items-start justify-between gap-3 text-sm text-gray-700"
                  >
                    <span className="min-w-0">
                      {new Date(e.clock_in_at).toLocaleDateString(locale, {
                        timeZone,
                      })}
                      {e.status === "rejected" && rejectionReason(e.note) ? (
                        <span className="block break-words text-xs text-ink-500">
                          {rejectionReason(e.note)}
                        </span>
                      ) : null}
                    </span>
                    <span className="flex shrink-0 items-center gap-2">
                      <span>
                        {hours(e.worked_minutes || 0)}
                        {labels.hoursUnit}
                      </span>
                      <span
                        className={`text-xs ${e.status === "rejected" ? "font-medium text-red-600" : "text-gray-500"}`}
                      >
                        {e.status === "approved"
                          ? labels.statusApproved
                          : e.status === "rejected"
                            ? labels.statusRejected
                            : labels.statusPending}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

export default HoursHistory;
