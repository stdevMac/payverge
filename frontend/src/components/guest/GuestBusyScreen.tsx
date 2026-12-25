"use client";

import React from "react";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";

/** The server asked this page to wait. It says so and tries again by itself. */
export default function GuestBusyScreen({
  secondsLeft,
  onRetry,
  retrying = false,
}: {
  secondsLeft: number;
  onRetry: () => void;
  retrying?: boolean;
}) {
  const { t } = useGuestTranslation();
  return (
    <div
      data-testid="guest-busy"
      className="flex min-h-[100dvh] items-center justify-center bg-warm-50 px-6"
    >
      <div className="w-full max-w-md text-center">
        <div role="status">
          <h1 className="mb-3 font-title text-heading-lg text-ink-950">
            {t("errors.billBusyTitle")}
          </h1>
          <p className="mb-4 text-body text-ink-600">{t("errors.billBusy")}</p>
        </div>
        {/* Outside the live region: a countdown must not be read out. */}
        <p className="mb-6 min-h-5 font-mono text-body-sm tabular-nums text-ink-600">
          {secondsLeft > 0
            ? t("errors.billBusyRetryIn", { seconds: secondsLeft })
            : ""}
        </p>
        <button
          type="button"
          onClick={onRetry}
          disabled={retrying}
          className="inline-flex min-h-11 items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-brand-dark disabled:cursor-not-allowed disabled:opacity-60"
        >
          {t("errors.tableNotFoundRetry")}
        </button>
      </div>
    </div>
  );
}
