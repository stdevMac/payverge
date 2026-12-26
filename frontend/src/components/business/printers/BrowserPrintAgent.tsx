"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import toast from "react-hot-toast";

import {
  agentCancelPrintJob,
  claimPrintJob,
  confirmPrinted,
  formatPrintJobStatus,
  markPresented,
  renewPrintLease,
  retryPrintJob,
  type PrintJob,
} from "@/api/print";
import ConfirmationModal from "@/components/business/modals/ConfirmationModal";
import { useStaffPermissionsContext } from "@/contexts/StaffPermissionsContext";
import { getApiErrorStatus } from "@/utils/apiError";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";

import {
  forgetPresented,
  rememberPresented,
  wasPresentedHere,
} from "./presentedPrintJobs";
import { useIframePrint } from "./useIframePrint";
import { getOrCreatePrintClientId, usePrintLeader } from "./usePrintLeader";
import { PrintStationSlot } from "./PrintStationSlot";
import { PrintStationTray } from "./PrintStationTray";
import { useSSEEvents, type SSEEvent } from "@/hooks/useSSEEvents";

const IDLE_RECOVERY_POLL_MS = 30_000;
const HIDDEN_RECOVERY_POLL_MS = 60_000;
const MAX_BACKOFF_MS = 120_000;
const RENEW_MS = 20_000;
const PRINT_ATTEMPTS = 3;
const PRINT_RETRY_DELAY_MS = 2_000;

/** The server no longer lets this station act on the job. */
const isJobGone = (error: unknown): boolean => {
  const status = getApiErrorStatus(error);
  return status === 409 || status === 404;
};

export interface BrowserPrintAgentProps {
  businessId: number;
  /** Explicit browser printer assigned to this workstation. */
  printerId: number | null;
  /** When false, agent is idle (logout / no access). */
  enabled?: boolean;
  /** Owner bypasses staff permission checks. */
  isOwner?: boolean;
  /** Removes the station assignment, and any stopped one, from this browser. */
  onStopStation?: () => void;
  /** Stops the station but keeps it startable from here; see onResumeStation. */
  onPauseStation?: () => void;
  /** Printer of the station last stopped from this tray, if any. */
  stoppedPrinterId?: number | null;
  /** Starts the station that was stopped from this tray again. */
  onResumeStation?: () => void;
}

/**
 * Single-leader browser print consumer. Mount once in the operator shell when
 * the user can print. Elects one tab per business, claims jobs, presents via
 * useIframePrint, then shows a non-blocking confirmation panel — never
 * auto-marks printed.
 */
export default function BrowserPrintAgent({
  businessId,
  printerId,
  enabled = true,
  isOwner = false,
  onStopStation,
  onPauseStation,
  stoppedPrinterId = null,
  onResumeStation,
}: BrowserPrintAgentProps) {
  const { locale } = useSimpleLocale();
  const t = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      const result = getTranslation(`printers.${key}`, locale, params);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  // formatPrintJobStatus returns a stable status KEY (not English); translate it
  // through printers.status.*. Unknown/future backend statuses have no key, so
  // getTranslation falls back to a sentence-cased leaf — still safe, never raw enum.
  const statusLabel = useCallback(
    (status: PrintJob["status"] | null | undefined): string =>
      t(`status.${formatPrintJobStatus(status)}`),
    [t],
  );

  const { permissions, isLoading: permsLoading } = useStaffPermissionsContext();
  const canPrint =
    isOwner ||
    permissions.some((permission) =>
      ["print:bill", "print:receipt", "orders:kitchen"].includes(permission),
    );

  // Without printer settings a station can only be started again from here.
  const canOpenPrinterSettings =
    isOwner || permissions.includes("printers:read");

  const stationPrinterId = printerId ?? 0;
  const active = Boolean(
    enabled &&
    businessId > 0 &&
    stationPrinterId > 0 &&
    canPrint &&
    !permsLoading,
  );
  const [leaderEpoch, setLeaderEpoch] = useState(0);
  // Leadership usually arrives after the first tick, which by then sleeps for
  // the whole idle interval; this runs the poll at once instead.
  const pollNowRef = useRef<(() => void) | null>(null);
  // A claim is on its way, or a ticket on its way to the print dialog.
  const claimingRef = useRef(false);
  const processingRef = useRef(false);
  const { isLeader, yieldIfHidden } = usePrintLeader(
    active ? businessId : 0,
    () => {
      setLeaderEpoch((n) => n + 1);
      pollNowRef.current?.();
    },
    () => claimingRef.current || processingRef.current,
  );
  const { print } = useIframePrint();

  const [clientId] = useState(() => getOrCreatePrintClientId());
  const [currentJob, setCurrentJob] = useState<PrintJob | null>(null);
  const [awaitingConfirm, setAwaitingConfirm] = useState(false);
  const [lastError, setLastError] = useState<string | null>(null);
  const [pendingCount, setPendingCount] = useState(0);
  const [online, setOnline] = useState(
    typeof navigator !== "undefined" ? navigator.onLine : true,
  );
  const [busy, setBusy] = useState(false);
  // Lives here, not in the tray: the tray comes and goes with the queue.
  const [confirmStop, setConfirmStop] = useState(false);
  const wake = useCallback(() => pollNowRef.current?.(), []);
  const onPrintEvent = useCallback(
    (event: SSEEvent) => {
      if (!event.type.startsWith("print.")) return;
      if (Number(event.data.printer_id) !== stationPrinterId) return;
      wake();
    },
    [stationPrinterId, wake],
  );
  useSSEEvents({
    businessId,
    enabled: active,
    onEvent: onPrintEvent,
    onReconnect: wake,
  });
  const showTray =
    !online || pendingCount > 0 || currentJob !== null || lastError !== null;
  // leaderEpoch forces tray re-render when Web Lock leadership is acquired.
  void leaderEpoch;

  const abortRef = useRef<AbortController | null>(null);
  const backoffRef = useRef(IDLE_RECOVERY_POLL_MS);
  // A poll was asked for while a claim was on its way.
  const pollAgainRef = useRef(false);
  // Synchronous mirrors of currentJob/busy for the async print and renew paths.
  const heldJobRef = useRef<number | null>(null);
  const busyRef = useRef(false);

  // Cleanup on unmount / business switch / logout.
  useEffect(() => {
    abortRef.current?.abort();
    abortRef.current = new AbortController();
    return () => {
      abortRef.current?.abort();
      abortRef.current = null;
      heldJobRef.current = null;
      setCurrentJob(null);
      setAwaitingConfirm(false);
      setConfirmStop(false);
    };
  }, [businessId, active]);

  useEffect(() => {
    const onOnline = () => setOnline(true);
    const onOffline = () => setOnline(false);
    window.addEventListener("online", onOnline);
    window.addEventListener("offline", onOffline);
    return () => {
      window.removeEventListener("online", onOnline);
      window.removeEventListener("offline", onOffline);
    };
  }, []);

  // Timers in a hidden tab can be a minute late, so do not wait for them.
  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState !== "hidden") wake();
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, [wake]);

  const signal = () => abortRef.current?.signal;

  // Clearing the job also restarts the poll loop, so the queue moves on.
  const releaseJob = useCallback((jobId: number) => {
    if (heldJobRef.current !== jobId) return false;
    heldJobRef.current = null;
    setCurrentJob(null);
    setAwaitingConfirm(false);
    setLastError(null);
    return true;
  }, []);

  /** Drops a job another station, a cancel or an expired lease took away. */
  const dropGoneJob = useCallback(
    (error: unknown, jobId: number): boolean => {
      if (!isJobGone(error)) return false;
      if (releaseJob(jobId)) toast(t("agent.jobReleased", { id: jobId }));
      return true;
    },
    [releaseJob, t],
  );

  const presentJob = useCallback(
    async (job: PrintJob) => {
      const jobSignal = abortRef.current?.signal;
      const stillHeld = () =>
        !jobSignal?.aborted && heldJobRef.current === job.id;
      processingRef.current = true;
      heldJobRef.current = job.id;
      setCurrentJob(job);
      setAwaitingConfirm(false);
      try {
        if (!wasPresentedHere(businessId, job.id)) {
          const html = job.payload_html;
          if (!html) throw new Error(t("agent.missingHtml"));
          for (let attempt = 1; ; attempt += 1) {
            try {
              await print(html);
              break;
            } catch (e) {
              // print() only rejects before a print dialog opened, so nothing
              // reached the paper and another try cannot make a second copy.
              if (attempt >= PRINT_ATTEMPTS) throw e;
              await new Promise((resolve) =>
                setTimeout(resolve, PRINT_RETRY_DELAY_MS),
              );
              if (!stillHeld()) return;
            }
          }
          rememberPresented(businessId, job.id);
        }
        if (!stillHeld()) return;
        await markPresented(businessId, job.id, clientId, {
          signal: jobSignal,
        });
        if (!stillHeld()) return;
        setAwaitingConfirm(true);
        setLastError(null);
      } catch (e) {
        if ((e as Error).name === "AbortError" || !stillHeld()) return;
        if (dropGoneJob(e, job.id)) return;
        // Only the operator knows whether paper came out: ask, never reprint.
        setLastError((e as Error).message || t("agent.presentError"));
        setAwaitingConfirm(true);
      } finally {
        processingRef.current = false;
      }
    },
    [businessId, clientId, dropGoneJob, print, t],
  );

  // What an answered claim still needs if the poll loop restarted meanwhile.
  const stationKey = active ? `${businessId}:${stationPrinterId}` : null;
  const latestRef = useRef({ stationKey, presentJob });
  latestRef.current = { stationKey, presentJob };

  // Leader poll loop.
  useEffect(() => {
    if (!active || !clientId) return;

    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;

    const schedule = (ms: number) => {
      if (cancelled) return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        void tick();
      }, ms);
    };

    const tick = async () => {
      if (cancelled) return;
      if (!isLeader.current) {
        schedule(IDLE_RECOVERY_POLL_MS);
        return;
      }
      if (!online || document.visibilityState === "hidden") {
        schedule(
          document.visibilityState === "hidden"
            ? HIDDEN_RECOVERY_POLL_MS
            : MAX_BACKOFF_MS,
        );
        return;
      }
      // Hold claiming while the operator confirms the current job. The lease
      // renew loop keeps it live; the next claim refreshes server queue depth.
      // The refs count too: this closure can be older than the job it presented.
      if (
        awaitingConfirm ||
        processingRef.current ||
        currentJob ||
        heldJobRef.current !== null
      ) {
        schedule(RENEW_MS);
        return;
      }

      // One claim at a time: a second one could take a job while this station
      // is about to print the first.
      if (claimingRef.current) {
        pollAgainRef.current = true;
        return;
      }

      try {
        claimingRef.current = true;
        pollAgainRef.current = false;
        const { job, pending_count } = await claimPrintJob(
          businessId,
          clientId,
          stationPrinterId,
          { signal: signal() },
        ).finally(() => {
          claimingRef.current = false;
        });
        if (cancelled) {
          // The server already gave this browser the job, so dropping it would
          // hold it back until the lease runs out.
          if (job && latestRef.current.stationKey === stationKey) {
            await latestRef.current.presentJob(job);
          } else if (job) {
            void retryPrintJob(businessId, job.id, clientId).catch(() => {});
          }
          return;
        }
        setPendingCount(pending_count);
        setLastError(null);
        backoffRef.current = IDLE_RECOVERY_POLL_MS;
        if (job) {
          await presentJob(job);
          if (heldJobRef.current === null) {
            schedule(0);
            return;
          }
        }
        // The hidden branch returned above, so this successful claim path is
        // necessarily visible. Keeping the branch here confused TypeScript's
        // control-flow narrowing and made production typecheck fail.
        schedule(IDLE_RECOVERY_POLL_MS);
      } catch (e) {
        if (cancelled || (e as Error).name === "AbortError") return;
        const msg = (e as Error).message || "";
        // 429 empty-poll throttle — back off quietly. The printers client
        // carries the status; the message is the backend's own wording.
        if (getApiErrorStatus(e) === 429 || msg.includes("429")) {
          backoffRef.current = Math.min(
            MAX_BACKOFF_MS,
            backoffRef.current * 1.5,
          );
        } else {
          setLastError(msg || t("agent.claimError"));
          backoffRef.current = Math.min(MAX_BACKOFF_MS, backoffRef.current * 2);
        }
        schedule(backoffRef.current);
      } finally {
        yieldIfHidden();
        if (pollAgainRef.current) {
          pollAgainRef.current = false;
          pollNowRef.current?.();
        }
      }
    };

    schedule(0);
    pollNowRef.current = () => {
      if (timer) clearTimeout(timer);
      void tick();
    };
    return () => {
      cancelled = true;
      pollNowRef.current = null;
      if (timer) clearTimeout(timer);
    };
  }, [
    active,
    businessId,
    clientId,
    online,
    awaitingConfirm,
    currentJob,
    isLeader,
    presentJob,
    stationKey,
    stationPrinterId,
    t,
    yieldIfHidden,
  ]);

  // Lease renew while holding a job.
  useEffect(() => {
    if (!active || !currentJob || !clientId) return;
    // Not only while leading: a tab that hid hands the queue over, but its own
    // ticket still waits for an answer here.
    const id = setInterval(() => {
      void renewPrintLease(businessId, currentJob.id, clientId, {
        signal: signal(),
      }).catch((e) => {
        // An operator answer in flight settles the job itself. Other failures
        // are transient: the next renew or claim recovers.
        if (!busyRef.current) dropGoneJob(e, currentJob.id);
      });
    }, RENEW_MS);
    return () => clearInterval(id);
  }, [active, businessId, clientId, currentJob, dropGoneJob]);

  const settleJob = async (
    action: (job: PrintJob) => Promise<void>,
    fallbackKey: string,
  ) => {
    const job = currentJob;
    if (!job || busyRef.current) return;
    busyRef.current = true;
    setBusy(true);
    try {
      await action(job);
      forgetPresented(businessId, job.id);
      releaseJob(job.id);
    } catch (e) {
      if ((e as Error).name === "AbortError") return;
      if (dropGoneJob(e, job.id)) return;
      setLastError((e as Error).message || t(fallbackKey));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  const onConfirm = () =>
    settleJob(
      (job) =>
        confirmPrinted(businessId, job.id, clientId, { signal: signal() }),
      "agent.confirmError",
    );

  const onRetry = () =>
    settleJob((job) => {
      // Forget first: the server may requeue the job and the answer get lost.
      forgetPresented(businessId, job.id);
      return retryPrintJob(businessId, job.id, clientId, { signal: signal() });
    }, "agent.retryError");

  const onCancel = () =>
    settleJob(
      (job) =>
        agentCancelPrintJob(businessId, job.id, clientId, "operator cancel", {
          signal: signal(),
        }),
      "agent.cancelError",
    );

  if (!active) {
    const canResume =
      enabled &&
      businessId > 0 &&
      canPrint &&
      !permsLoading &&
      !canOpenPrinterSettings &&
      printerId === null &&
      stoppedPrinterId !== null &&
      onResumeStation !== undefined;
    if (!canResume) return null;
    return (
      <PrintStationSlot
        role="status"
        data-testid="print-station-stopped"
        cardClassName="fixed bottom-[calc(5rem+env(safe-area-inset-bottom))] right-4 z-40 flex lg:bottom-4 max-w-xs flex-wrap items-center gap-2 rounded-xl border border-warm-200 bg-white/95 p-3 text-xs text-ink-700 shadow-md backdrop-blur"
        barClassName="flex flex-wrap items-center gap-2 border-t border-warm-200 bg-white px-3 py-2 text-xs text-ink-700 sm:px-4"
      >
        {() => (
          <>
            <span>{t("agent.stationStopped")}</span>
            <button
              type="button"
              onClick={onResumeStation}
              className="rounded-lg bg-brand px-2.5 py-1.5 font-semibold text-white hover:bg-brand-dark"
            >
              {t("agent.resumeStation")}
            </button>
            <button
              type="button"
              onClick={() => onStopStation?.()}
              className="rounded-lg border border-warm-300 px-2.5 py-1.5 font-medium text-ink-700 hover:bg-warm-50"
            >
              {getTranslation("common.dismiss", locale) as string}
            </button>
          </>
        )}
      </PrintStationSlot>
    );
  }

  const showDialog = awaitingConfirm && currentJob !== null;

  return (
    <>
      {/* The dialog takes the tray's corner and shows its own errors. */}
      {showTray && !showDialog && (
        <PrintStationTray
          online={online && isLeader.current}
          isLeader={isLeader.current}
          pendingCount={pendingCount}
          currentJob={currentJob}
          lastError={lastError}
          statusLabel={
            currentJob ? statusLabel(currentJob.status) : t("agent.idle")
          }
          onDismissError={() => setLastError(null)}
          onReconnect={() => {
            setLastError(null);
            wake();
          }}
          onStopStation={() => setConfirmStop(true)}
        />
      )}

      <ConfirmationModal
        isOpen={confirmStop}
        onOpenChange={() => setConfirmStop(false)}
        title={t("agent.stopConfirmTitle")}
        description={t("agent.stopConfirmBody")}
        confirmLabel={t("stopStation")}
        isDanger
        onConfirm={() =>
          canOpenPrinterSettings ? onStopStation?.() : onPauseStation?.()
        }
      />

      {showDialog && (
        <div
          role="dialog"
          aria-modal="false"
          aria-labelledby="print-confirm-title"
          className="fixed bottom-[calc(5rem+env(safe-area-inset-bottom))] right-4 z-50 w-[calc(100vw-2rem)] max-w-sm lg:bottom-4 rounded-2xl border border-warm-200 bg-white p-4 shadow-lg"
        >
          <h2
            id="print-confirm-title"
            className="font-serif text-lg text-ink-900"
          >
            {t("agent.confirmTitle")}
          </h2>
          <p className="mt-1 text-sm text-ink-600">{t("agent.confirmBody")}</p>
          <p className="mt-2 text-xs text-ink-500">
            {t("agent.jobMeta", {
              id: currentJob.id,
              kind: t(`kindLabels.${currentJob.kind}`),
              status: statusLabel(currentJob.status),
            })}
          </p>
          {lastError && (
            <p className="mt-2 text-sm text-rose-700" role="alert">
              {t("agent.lastError", { error: lastError })}
            </p>
          )}
          <div className="mt-4 flex flex-wrap gap-2">
            <button
              type="button"
              disabled={busy}
              onClick={() => void onConfirm()}
              className="rounded-xl bg-brand px-3 py-2 text-sm font-semibold text-white hover:bg-brand-dark disabled:opacity-50"
            >
              {t("agent.printed")}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => void onRetry()}
              className="rounded-xl border border-warm-300 bg-warm-50 px-3 py-2 text-sm font-semibold text-ink-800 hover:bg-warm-100 disabled:opacity-50"
            >
              {t("agent.retry")}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => void onCancel()}
              className="rounded-xl px-3 py-2 text-sm font-semibold text-rose-700 hover:bg-rose-50 disabled:opacity-50"
            >
              {t("agent.cancel")}
            </button>
          </div>
        </div>
      )}
    </>
  );
}
