"use client";

import { useEffect, useMemo, useState } from "react";
import { addLocalDays } from "@/utils/zonedDateTime";

export interface BusinessOperatingHour {
  day_of_week: number;
  open_time: string;
  close_time: string;
  kitchen_close_time?: string | null;
  is_closed?: boolean;
}

export interface BusinessOperatingException {
  exception_date: string; // YYYY-MM-DD
  open_time?: string | null;
  close_time?: string | null;
  kitchen_close_time?: string | null;
  is_closed: boolean;
}

export interface BusinessOpenStatus {
  isOpen: boolean;
  businessDate: string;
  businessTime: string;
  /** The period in force now: today's, else the rest of last night's, from 00:00. */
  current: BusinessOperatingHour | null;
  /** When closed: today's next period, else today's first. Null when closed all day. */
  next: BusinessOperatingHour | null;
}

const weekdayMap: Record<string, number> = {
  Sun: 0,
  Mon: 1,
  Tue: 2,
  Wed: 3,
  Thu: 4,
  Fri: 5,
  Sat: 6,
};

const parseClockMinutes = (value?: string | null): number | null => {
  if (!value) {
    return null;
  }

  const [hour, minute] = value.split(":").map(Number);
  if (Number.isNaN(hour) || Number.isNaN(minute)) {
    return null;
  }

  return hour * 60 + minute;
};

const isKnownTimezone = (timezone: string): boolean => {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: timezone });
    return true;
  } catch {
    return false;
  }
};

const getBusinessParts = (date: Date, timezone?: string) => {
  const formatter = new Intl.DateTimeFormat("en-US", {
    // UTC when missing or unknown, like the server.
    timeZone: timezone && isKnownTimezone(timezone) ? timezone : "UTC",
    weekday: "short",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    // Not hour12: false, which calls the hour after midnight "24".
    hourCycle: "h23",
  });

  const parts = formatter.formatToParts(date);
  const lookup = Object.fromEntries(
    parts
      .filter((part) => part.type !== "literal")
      .map((part) => [part.type, part.value]),
  ) as Record<string, string>;

  return {
    weekday: weekdayMap[lookup.weekday] ?? date.getUTCDay(),
    minutes:
      (Number.parseInt(lookup.hour || "0", 10) * 60) +
      Number.parseInt(lookup.minute || "0", 10),
    businessDate: `${lookup.year}-${lookup.month}-${lookup.day}`,
    businessTime: `${lookup.hour}:${lookup.minute}`,
  };
};

/** Effective dining close: kitchen close when set, otherwise door close. */
const effectiveCloseMinutes = (hours: {
  close_time: string;
  kitchen_close_time?: string | null;
}): number | null => {
  const kitchen = parseClockMinutes(hours.kitchen_close_time);
  if (kitchen !== null) {
    return kitchen;
  }
  return parseClockMinutes(hours.close_time);
};

export const getBusinessOpenStatus = (
  operatingHours: BusinessOperatingHour[],
  timezone?: string,
  now: Date = new Date(),
  exceptions: BusinessOperatingException[] = [],
): BusinessOpenStatus => {
  const parts = getBusinessParts(now, timezone);

  // A special date replaces the weekly hours of its own date only, so last
  // night's service still runs to its end on a date marked closed.
  const hoursOn = (date: string, weekday: number): BusinessOperatingHour[] => {
    const exception = exceptions.find((row) => row.exception_date === date);
    if (!exception) {
      return operatingHours.filter((hours) => hours.day_of_week === weekday);
    }
    return [
      {
        day_of_week: weekday,
        open_time: exception.open_time || "00:00",
        close_time: exception.close_time || "23:59",
        kitchen_close_time: exception.kitchen_close_time,
        is_closed: exception.is_closed,
      },
    ];
  };
  const hoursForToday = hoursOn(parts.businessDate, parts.weekday);
  const previousDayHours = hoursOn(
    addLocalDays(parts.businessDate, -1),
    (parts.weekday + 6) % 7,
  );

  const isWithinHours = (hours?: BusinessOperatingHour | null) => {
    if (!hours || hours.is_closed) {
      return false;
    }

    const openMinutes = parseClockMinutes(hours.open_time);
    const closeMinutes = effectiveCloseMinutes(hours);
    if (openMinutes === null || closeMinutes === null) {
      return false;
    }

    if (closeMinutes > openMinutes) {
      return parts.minutes >= openMinutes && parts.minutes < closeMinutes;
    }

    // Overnight: today's part starts at opening, and the part after midnight
    // is the previous day's. Equal times mean 24 hours.
    return closeMinutes === openMinutes || parts.minutes >= openMinutes;
  };

  const openToday = hoursForToday.find((h) => isWithinHours(h));
  const openFromPreviousOvernight = previousDayHours.find((previous) => {
    if (previous.is_closed) return false;
    const previousOpen = parseClockMinutes(previous.open_time);
    const previousClose = effectiveCloseMinutes(previous);
    if (previousOpen === null || previousClose === null) {
      return false;
    }
    return previousClose <= previousOpen && parts.minutes < previousClose;
  });

  const current =
    openToday ??
    (openFromPreviousOvernight
      ? { ...openFromPreviousOvernight, open_time: "00:00" }
      : null);
  const usableToday = hoursForToday.filter(
    (h) => !h.is_closed && parseClockMinutes(h.open_time) !== null,
  );
  const next = current
    ? null
    : (usableToday.find(
        (h) => (parseClockMinutes(h.open_time) ?? 0) > parts.minutes,
      ) ??
      usableToday[0] ??
      null);

  return {
    isOpen: current !== null,
    current,
    next,
    businessDate: parts.businessDate,
    businessTime: parts.businessTime,
  };
};

export function useBusinessOpenStatus(
  operatingHours: BusinessOperatingHour[],
  timezone?: string,
  exceptions: BusinessOperatingException[] = [],
) {
  const [now, setNow] = useState(() => new Date());

  useEffect(() => {
    const interval = window.setInterval(() => {
      setNow(new Date());
    }, 60_000);

    return () => window.clearInterval(interval);
  }, []);

  return useMemo(
    () => getBusinessOpenStatus(operatingHours, timezone, now, exceptions),
    [now, operatingHours, timezone, exceptions],
  );
}
