"use client";

import React from "react";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import PeriodTabs from "@/components/business/shared/PeriodTabs";
import { PanelFailure } from "@/components/ui/AsyncState";

/** Localized "Try again" shared by the analytics panels. */
function usePanelRetryLabel(): string {
  const { locale } = useSimpleLocale();
  const label = getTranslation(
    "businessDashboard.dashboard.todayLive.retry",
    locale,
  );
  return Array.isArray(label) ? label[0] : label;
}

/**
 * Failed analytics panel. The header and period tabs stay, so the operator can
 * retry or pick another period without reloading the page.
 */
export default function PanelLoadError<K extends string>({
  title,
  subtitle,
  periods,
  period,
  onPeriodChange,
  periodLabel,
  errorTitle,
  message,
  onRetry,
}: {
  title: string;
  subtitle: string;
  periods: { key: K; label: string }[];
  period: K;
  onPeriodChange: (period: K) => void;
  periodLabel: string;
  errorTitle: string;
  message: string;
  onRetry: () => void;
}) {
  const retryLabel = usePanelRetryLabel();
  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:justify-between sm:items-center gap-4">
        <div>
          <h2 className="text-xl font-semibold text-ink-900">{title}</h2>
          <p className="text-sm text-ink-600">{subtitle}</p>
        </div>
        <PeriodTabs
          options={periods}
          value={period}
          onChange={onPeriodChange}
          ariaLabel={periodLabel}
        />
      </div>
      <PanelFailure
        title={errorTitle}
        message={message}
        retryLabel={retryLabel}
        onRetry={onRetry}
      />
    </div>
  );
}

/** Loading and failure states for a daily trend chart; renders the chart otherwise. */
export function TrendState({
  loading,
  error,
  errorTitle,
  message,
  onRetry,
  children,
}: {
  loading: boolean;
  error: string | null;
  errorTitle: string;
  message: string;
  onRetry: () => void;
  children: React.ReactNode;
}) {
  const retryLabel = usePanelRetryLabel();
  if (loading) {
    return (
      <div
        aria-busy="true"
        data-testid="trend-loading"
        className="h-56 animate-pulse rounded-xl bg-warm-100"
      />
    );
  }
  if (error) {
    return (
      <PanelFailure
        title={errorTitle}
        message={message}
        retryLabel={retryLabel}
        onRetry={onRetry}
      />
    );
  }
  return <>{children}</>;
}
