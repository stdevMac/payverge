import type {
  BusinessOperatingException,
  BusinessOperatingHour,
} from "@/hooks/useBusinessOpenStatus";

/** Day-of-week (0=Sunday) for a YYYY-MM-DD business date key; null on garbage. */
export function parseBusinessDateDow(businessDate?: string): number | null {
  if (!businessDate || !/^\d{4}-\d{2}-\d{2}$/.test(businessDate)) return null;
  const parsed = new Date(`${businessDate}T12:00:00Z`);
  return Number.isNaN(parsed.getTime()) ? null : parsed.getUTCDay();
}

/**
 * The weekly hours to list, with today's row replaced by today's special date
 * if there is one, so the list agrees with the open/closed badge
 * (getBusinessOpenStatus, which fills missing times the same way).
 */
export function withTodaysException(
  hours: BusinessOperatingHour[],
  exceptions: BusinessOperatingException[],
  businessDate: string,
): BusinessOperatingHour[] {
  const today = parseBusinessDateDow(businessDate);
  const exception = exceptions.find(
    (row) => row.exception_date === businessDate,
  );
  if (today === null || !exception || hours.length === 0) return hours;
  return [
    ...hours.filter((row) => row.day_of_week !== today),
    {
      day_of_week: today,
      open_time: exception.open_time || "00:00",
      close_time: exception.close_time || "23:59",
      is_closed: exception.is_closed,
    },
  ];
}
