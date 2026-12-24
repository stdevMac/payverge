"use client";

import React from "react";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import {
  getBusinessOpenStatus,
  type BusinessOperatingException,
  type BusinessOperatingHour,
} from "@/hooks/useBusinessOpenStatus";
import { formatGuestClockTime, isAllDayWindow } from "@/utils/guestClockTime";

interface OpenClosedPillProps {
  hours?: BusinessOperatingHour[] | null;
  /** Special dates; each replaces the weekly hours of its own date. */
  exceptions?: BusinessOperatingException[] | null;
  /**
   * IANA timezone of the business. When provided the open/closed decision is
   * computed in the venue's local time rather than the device's. Without it
   * UTC is used, like on the server.
   */
  timezone?: string;
  /**
   * Override "now" for deterministic tests. Defaults to new Date().
   */
  now?: Date;
}

function formatTime(time: string, locale: string): string {
  return formatGuestClockTime(time, locale);
}

function OpenClosedPill({ hours, exceptions, timezone, now }: OpenClosedPillProps) {
  const { t, currentLanguage } = useGuestTranslation();

  if (!hours || hours.length === 0) {
    return null;
  }

  // The same reading of hours as the venue page, and as ordering on the server.
  const { current, next } = getBusinessOpenStatus(
    hours,
    timezone,
    now ?? new Date(),
    exceptions ?? [],
  );

  if (current) {
    // open == close is a full day (e.g. 00:00–00:00): "Open until 00:00"
    // would read as closing at midnight, so say "Open 24 hours" instead.
    const allDay = isAllDayWindow(current.open_time, current.close_time);
    return (
      <span
        data-testid="landing-open-pill"
        className="inline-flex items-center gap-1.5 rounded-full border border-emerald-200 bg-emerald-50 px-3 py-1 text-label uppercase tracking-wider text-emerald-700"
      >
        <span className="inline-flex h-1.5 w-1.5 rounded-full bg-emerald-500" />
        {allDay
          ? t("businessPage.open24Hours")
          : t("landing.statusOpenUntil", {
              time: formatTime(current.close_time, currentLanguage),
            })}
      </span>
    );
  }

  // Not open. If today has usable hours, tell the guest when it opens;
  // otherwise the venue is closed for the day.
  if (!next) {
    return (
      <span
        data-testid="landing-open-pill"
        className="inline-flex items-center gap-1.5 rounded-full border border-rose-200 bg-rose-50 px-3 py-1 text-label uppercase tracking-wider text-rose-700"
      >
        <span className="inline-flex h-1.5 w-1.5 rounded-full bg-rose-500" />
        {t("landing.statusClosedToday")}
      </span>
    );
  }

  return (
    <span
      data-testid="landing-open-pill"
      className="inline-flex items-center gap-1.5 rounded-full border border-rose-200 bg-rose-50 px-3 py-1 text-label uppercase tracking-wider text-rose-700"
    >
      <span className="inline-flex h-1.5 w-1.5 rounded-full bg-rose-500" />
      {t("landing.statusOpensAt", {
        time: formatTime(next.open_time, currentLanguage),
      })}
    </span>
  );
}

export default OpenClosedPill;
