"use client";

import { useCallback, useState } from "react";
import { ChevronUp } from "lucide-react";

import type { PrintJob } from "@/api/print";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import { PrintStationSlot } from "./PrintStationSlot";

export interface PrintStationTrayProps {
  online: boolean;
  isLeader: boolean;
  pendingCount: number;
  currentJob: PrintJob | null;
  lastError: string | null;
  statusLabel: string;
  onDismissError: () => void;
  onReconnect: () => void;
  /** Asks to stop; the agent shows the confirmation. */
  onStopStation: () => void;
}

/**
 * What the print station on this device is doing. In the dashboard it is one
 * line that opens on tap, and opens by itself when a ticket failed.
 */
export function PrintStationTray({
  online,
  isLeader,
  pendingCount,
  currentJob,
  lastError,
  statusLabel,
  onDismissError,
  onReconnect,
  onStopStation,
}: PrintStationTrayProps) {
  const { locale } = useSimpleLocale();
  const [expanded, setExpanded] = useState(false);
  const t = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      const result = getTranslation(`printers.${key}`, locale, params);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  const status = (
    <>
      <span
        className={`inline-block h-2 w-2 shrink-0 rounded-full ${
          online ? "bg-emerald-500" : "bg-ink-300"
        }`}
        aria-hidden
      />
      <span className="whitespace-nowrap font-semibold text-ink-800">
        {online ? t("agent.stationOnline") : t("agent.stationOffline")}
      </span>
      <span
        className={`whitespace-nowrap rounded px-1.5 py-0.5 text-xs font-medium ${
          isLeader ? "bg-brand-50 text-brand-800" : "bg-warm-100 text-ink-600"
        }`}
      >
        {isLeader ? t("agent.leader") : t("agent.follower")}
      </span>
    </>
  );
  const pending = `${t("agent.pendingCount", { count: pendingCount })} · ${statusLabel}`;

  return (
    <PrintStationSlot
      data-testid="print-station-tray"
      cardClassName="fixed bottom-[calc(5rem+env(safe-area-inset-bottom))] right-4 z-40 lg:bottom-4 max-w-xs rounded-xl border border-warm-200 bg-white/95 p-3 text-xs shadow-md backdrop-blur"
      barClassName="border-t border-warm-200 bg-white px-3 text-xs sm:px-4"
      role="status"
      aria-live="polite"
    >
      {(inShell) => (
        <>
          {inShell ? (
            <button
              type="button"
              aria-expanded={expanded || lastError !== null}
              onClick={() => setExpanded((open) => !open)}
              className="flex min-h-11 w-full min-w-0 items-center gap-2 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-brand"
            >
              {status}
              <span className="min-w-0 truncate text-ink-600">{pending}</span>
              <ChevronUp
                className={`ml-auto h-4 w-4 shrink-0 text-ink-500 transition-transform ${
                  expanded || lastError ? "rotate-180" : ""
                }`}
                aria-hidden
              />
            </button>
          ) : (
            <>
              <div className="flex items-center gap-2">{status}</div>
              <p className="mt-1 text-ink-600">{pending}</p>
            </>
          )}
          {!inShell || expanded || lastError ? (
            <div className={inShell ? "pb-3" : undefined}>
              {currentJob && (
                <p className="mt-0.5 text-ink-700">
                  {t("agent.currentJob", {
                    id: currentJob.id,
                    kind: t(`kindLabels.${currentJob.kind}`),
                  })}
                </p>
              )}
              {lastError && (
                <p className="mt-1 text-rose-700" role="alert">
                  {t("agent.lastError", { error: lastError })}
                </p>
              )}
              <p className="mt-2 text-xs leading-snug text-ink-600">
                {t("agent.setupHint")}
              </p>
              <div className="mt-2 flex flex-wrap gap-2">
                {lastError && (
                  <button
                    type="button"
                    onClick={onDismissError}
                    className="rounded-lg border border-warm-300 min-h-11 px-3 py-1.5 font-medium text-ink-700 hover:bg-warm-50"
                  >
                    {t("agent.dismissError")}
                  </button>
                )}
                <button
                  type="button"
                  onClick={onReconnect}
                  className="rounded-lg bg-brand min-h-11 px-3 py-1.5 font-semibold text-white hover:bg-brand-dark"
                >
                  {t("agent.reconnect")}
                </button>
                <button
                  type="button"
                  onClick={onStopStation}
                  className="rounded-lg border border-warm-300 min-h-11 px-3 py-1.5 font-medium text-ink-700 hover:bg-warm-50"
                >
                  {t("stopStation")}
                </button>
              </div>
            </div>
          ) : null}
        </>
      )}
    </PrintStationSlot>
  );
}
