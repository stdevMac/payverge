"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { brandLinks } from "@/config/brand";
import {
  completeOnboarding,
  getSetupStatus,
  type SetupStatusResponse,
} from "@/api/onboarding";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { countKey } from "@/i18n/countForm";
import {
  safeActivationToken,
  trackOptionalActivationEvent,
} from "@/lib/analytics/activationEvents";
import {
  btnGhostIcon,
  btnPrimary,
  btnSecondary,
} from "@/components/ui/buttonStyles";
import GuideRow from "./GuideRow";
import PaymentChooser, { type CardProvider } from "./PaymentChooser";
import {
  REQUIRED_STEPS,
  missingRequiredSteps,
  resolveGuideView,
  resolveServiceProgress,
  type GuideView,
  type RequiredStepId,
  type ServiceStepId,
  type StepState,
} from "./setupGuide";
import { publishSetupStatus, readSetupStatus } from "./setupStatusCache";

type TrackedStep = RequiredStepId | "staff" | "payment" | "layout";

const TAB_MAP: Record<RequiredStepId, string> = {
  menu: "menu",
  tables: "tables",
  business_profile: "settings",
};

const HIDDEN_TTL_MS = 24 * 60 * 60 * 1000;
const MAX_AUTOMATIC_RETRIES = 2;
const RETRY_BASE_DELAY_MS = 500;

const hiddenKey = (id: number) => `payverge_hub_hidden_until_${id}`;
const forceShowKey = (id: number) => `payverge_hub_force_show_${id}`;
// Permanent (no TTL) opt-out of the "You're live" card.
const dismissedKey = (id: number) => `payverge_hub_celebration_dismissed_${id}`;
// This browser has guided the venue through its first service, so the first
// payment is news here.
const serviceSeenKey = (id: number) => `payverge_hub_service_seen_${id}`;
// The day this browser last saw the venue unpaid.
const unpaidDayKey = (id: number) => `payverge_hub_unpaid_day_${id}`;
// The server records a printed sheet. Someone who opens it and does not print
// moves on too, instead of being asked for it forever.
const qrOpenedKey = (id: number) => `payverge_hub_qr_opened_${id}`;

const linkButton =
  "inline-flex min-h-11 items-center rounded-md px-1 text-sm font-medium text-ink-600 underline-offset-2 transition-colors hover:text-ink-900 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand";
const cardClass =
  "rounded-2xl border border-warm-200 bg-white p-5 shadow-sm sm:p-6";

type LoadState = "loading" | "ready" | "refreshing" | "error";
type CompletionState = "idle" | "saving" | "error";
type Translate = (
  key: string,
  params?: Record<string, string | number>,
) => string;

/** What the page around the guide needs to know to stay consistent with it. */
export type GuideReport = GuideView | "loading" | "unavailable";

function activationDeviceClass() {
  if (typeof window === "undefined") return "unknown" as const;
  if (window.innerWidth < 768) return "mobile" as const;
  if (window.innerWidth < 1024) return "tablet" as const;
  return "desktop" as const;
}

function trackStep(
  event: "onboarding_step_viewed" | "onboarding_step_clicked",
  locale: string,
  step: TrackedStep,
  startedAtMs: number,
) {
  void trackOptionalActivationEvent(event, {
    locale: safeActivationToken(locale || "en", "en"),
    device_class: activationDeviceClass(),
    onboarding_step: safeActivationToken(step),
    elapsed_ms: Math.max(0, Date.now() - startedAtMs),
  }).catch(() => undefined);
}

function OnboardingStepView({
  locale,
  step,
  startedAtMs,
}: {
  locale: string;
  step: TrackedStep;
  startedAtMs: number;
}) {
  useEffect(() => {
    trackStep("onboarding_step_viewed", locale, step, startedAtMs);
  }, [locale, step, startedAtMs]);
  return null;
}

function readFlag(key: string): boolean {
  return (
    typeof window !== "undefined" && window.localStorage.getItem(key) === "1"
  );
}

function DashboardAddress({ url, t }: { url: string; t: Translate }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
    } catch {
      // Clipboard blocked: the address is on screen to select by hand.
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-wrap items-center gap-x-3 text-sm text-ink-600">
      <span className="min-w-0 break-words [overflow-wrap:anywhere]">
        {t("service.dashboardAddress", { url })}
      </span>
      <button
        type="button"
        onClick={() => void copy()}
        aria-label={t("service.copyAddress")}
        className={linkButton}
      >
        {t(copied ? "service.copied" : "service.copy")}
      </button>
      <span role="status" className="sr-only">
        {copied ? t("service.copied") : ""}
      </span>
    </div>
  );
}

export interface OnboardingHubProps {
  businessId: number;
  businessName: string;
  onboardingCompletedAt: string | null;
  refreshKey: number;
  /** Accepts a tab key, optionally with its own query ("plugins?plugin=stripe"). */
  onNavigateToTab: (tab: string) => void;
  onViewChange?: (view: GuideReport) => void;
  /** table_code of the venue's first table: the guest page the test order opens. */
  firstTableCode?: string | null;
  /** Full address of this dashboard, shown so the owner can find it again. */
  dashboardUrl?: string;
  /** Card providers this server offers; null while unknown. */
  cardProviders?: CardProvider[] | null;
  country?: string;
  cryptoAvailable?: boolean;
  /** Orders waiting in Kitchen; null while the live board is loading. */
  ordersAwaitingApproval?: number | null;
  /** Today's only paid bill, formatted. Shown when it must be the first ever. */
  firstPaymentAmount?: string | null;
  /**
   * Set for a manager: only the setup steps on these tabs are shown, and
   * nothing is saved on the owner's behalf.
   */
  managerTabs?: readonly string[];
}

export default function OnboardingHub({
  businessId,
  businessName,
  onboardingCompletedAt,
  refreshKey,
  onNavigateToTab,
  onViewChange,
  firstTableCode,
  dashboardUrl,
  cardProviders = null,
  country,
  cryptoAvailable = false,
  ordersAwaitingApproval = null,
  firstPaymentAmount,
  managerTabs,
}: OnboardingHubProps) {
  const { locale } = useSimpleLocale();
  const isManager = managerTabs !== undefined;
  const activationStartedAtRef = useRef(Date.now());
  const [status, setStatus] = useState<SetupStatusResponse | null>(() =>
    readSetupStatus(businessId),
  );
  const statusRef = useRef(status);
  const [loadState, setLoadState] = useState<LoadState>(() =>
    readSetupStatus(businessId) ? "refreshing" : "loading",
  );
  const [loadFailures, setLoadFailures] = useState(0);
  const loadFailuresRef = useRef(0);
  const [retryKey, setRetryKey] = useState(0);
  const [optimisticCompletedAt, setOptimisticCompletedAt] = useState<
    string | null
  >(null);
  const [completionState, setCompletionState] =
    useState<CompletionState>("idle");
  const completionInFlightRef = useRef(false);
  const [, setStorageTick] = useState(0);
  const [forceShow, setForceShow] = useState(false);
  const [paymentChooserOpen, setPaymentChooserOpen] = useState(false);

  // Consume the one-shot force_show override (set by the Settings "Reopen
  // setup wizard" action). Read it once on mount and clear it so the override
  // applies to exactly one visit — a later "Hide for today" or navigation is
  // then honored instead of being permanently overridden.
  useEffect(() => {
    if (typeof window === "undefined") return;
    if (window.sessionStorage.getItem(forceShowKey(businessId)) === "1") {
      setForceShow(true);
      window.sessionStorage.removeItem(forceShowKey(businessId));
    }
  }, [businessId]);

  useEffect(() => {
    let cancelled = false;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    setLoadState(statusRef.current ? "refreshing" : "loading");
    (async () => {
      try {
        const resp = await getSetupStatus(businessId);
        if (!cancelled) {
          statusRef.current = resp;
          setStatus(resp);
          setLoadState("ready");
          setLoadFailures(0);
          loadFailuresRef.current = 0;
          publishSetupStatus(businessId, resp);
        }
      } catch {
        if (!cancelled) {
          const nextFailure = Math.min(loadFailuresRef.current + 1, 3);
          loadFailuresRef.current = nextFailure;
          setLoadState("error");
          setLoadFailures(nextFailure);
          if (nextFailure <= MAX_AUTOMATIC_RETRIES) {
            const delay = RETRY_BASE_DELAY_MS * Math.pow(2, nextFailure - 1);
            retryTimer = setTimeout(() => {
              if (!cancelled) setRetryKey((key) => key + 1);
            }, delay);
          }
        }
      }
    })();
    return () => {
      cancelled = true;
      if (retryTimer) clearTimeout(retryTimer);
    };
  }, [businessId, refreshKey, retryKey]);

  const saveCompletion = useCallback(async () => {
    if (completionInFlightRef.current) return;
    completionInFlightRef.current = true;
    setCompletionState("saving");
    try {
      const resp = await completeOnboarding(businessId);
      setOptimisticCompletedAt(resp.completed_at ?? new Date().toISOString());
      setCompletionState("idle");
    } catch (err) {
      console.error("[OnboardingHub] completeOnboarding failed", err);
      setOptimisticCompletedAt(null);
      setCompletionState("error");
    } finally {
      completionInFlightRef.current = false;
    }
  }, [businessId]);

  // The endpoint is idempotent. This effect starts the first attempt; a failed
  // request remains visible and can be retried without overlapping calls.
  useEffect(() => {
    if (isManager || !status?.required_done) return;
    if ((optimisticCompletedAt ?? onboardingCompletedAt) !== null) return;
    if (completionState !== "idle") return;
    void saveCompletion();
  }, [
    isManager,
    status,
    onboardingCompletedAt,
    optimisticCompletedAt,
    completionState,
    saveCompletion,
  ]);

  const t = (key: string, params?: Record<string, string | number>): string => {
    const fullKey = `businessDashboard.setupProgress.${key}`;
    const result = params
      ? getTranslation(fullKey, locale, params)
      : getTranslation(fullKey, locale);
    return Array.isArray(result) ? result[0] || key : (result as string);
  };

  const tSpaces = (
    key: string,
    params?: Record<string, string | number>,
  ): string => {
    const fullKey = `spacesTables.${key}`;
    const result = params
      ? getTranslation(fullKey, locale, params)
      : getTranslation(fullKey, locale);
    return Array.isArray(result) ? result[0] || key : (result as string);
  };

  // Hide the hub for the rest of the day, and drop any active force_show
  // override so the dismissal actually takes effect on the next render.
  const handleHideForToday = () => {
    if (typeof window === "undefined") return;
    window.localStorage.setItem(
      hiddenKey(businessId),
      String(Date.now() + HIDDEN_TTL_MS),
    );
    setForceShow(false);
    setStorageTick((n) => n + 1);
  };

  // Close the "You're live" card for good on this device.
  const handleDismiss = () => {
    if (typeof window === "undefined") return;
    window.localStorage.setItem(dismissedKey(businessId), "1");
    setStorageTick((n) => n + 1);
  };

  const completedAt = optimisticCompletedAt ?? onboardingCompletedAt;
  const missing = (status ? missingRequiredSteps(status) : []).filter(
    (step) => !managerTabs || managerTabs.includes(TAB_MAP[step]),
  );

  let view: GuideView = "hidden";
  if (status) {
    // A corrupt (non-numeric) value is NaN and never compares as "later".
    const hiddenUntil =
      typeof window === "undefined"
        ? 0
        : Number(window.localStorage.getItem(hiddenKey(businessId)) ?? 0);
    view = resolveGuideView({
      status,
      reopened: forceShow,
      hiddenForToday: hiddenUntil > Date.now(),
      dismissed: readFlag(dismissedKey(businessId)),
      serviceSeen: readFlag(serviceSeenKey(businessId)),
      completedAt,
      now: Date.now(),
    });
    if (view === "setup" ? missing.length === 0 : isManager) view = "hidden";
  }

  const report: GuideReport = status
    ? view
    : loadState === "error"
      ? "unavailable"
      : "loading";
  useEffect(() => {
    onViewChange?.(report);
  }, [report, onViewChange]);

  const followsFirstPayment =
    view === "service" && status?.has_first_paid_bill === false;
  useEffect(() => {
    if (!followsFirstPayment) return;
    window.localStorage.setItem(serviceSeenKey(businessId), "1");
    window.localStorage.setItem(
      unpaidDayKey(businessId),
      new Date().toDateString(),
    );
  }, [followsFirstPayment, businessId, status]);

  if (status === null) {
    // A manager, or a venue that finished setup, does not need the guide: no
    // placeholder and no error for a card that may never appear.
    if (isManager || onboardingCompletedAt) return null;
    if (loadState !== "error") {
      return (
        <div
          role="status"
          aria-busy="true"
          aria-label={t("recovery.loading")}
          className={cardClass}
        >
          <div className="h-4 w-48 rounded bg-warm-200 motion-safe:animate-pulse" />
          <div className="mt-4 h-2 w-full rounded bg-warm-100 motion-safe:animate-pulse" />
          <span className="sr-only">{t("recovery.loading")}</span>
        </div>
      );
    }
    return (
      <div
        role="alert"
        className="rounded-2xl border border-rose-200 bg-white p-5 shadow-sm"
      >
        <p className="font-semibold text-ink-900">
          {t("recovery.loadErrorTitle")}
        </p>
        <div className="mt-3 flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={() => setRetryKey((key) => key + 1)}
            className={btnPrimary}
          >
            {t("recovery.retry")}
          </button>
          {loadFailures >= 2 && brandLinks.contactEmail ? (
            <a
              href={`mailto:${brandLinks.contactEmail}`}
              className={linkButton}
            >
              {t("recovery.support")}
            </a>
          ) : null}
        </div>
      </div>
    );
  }

  const stateLabel = (state: StepState) =>
    state === "unknown" ? undefined : t(`states.${state}`);
  const goToStep = (step: TrackedStep, tab: string) => {
    trackStep(
      "onboarding_step_clicked",
      locale,
      step,
      activationStartedAtRef.current,
    );
    onNavigateToTab(tab);
  };

  const openPrintSheet = () => {
    // One-shot hand-off: TableManager opens the print-all sheet once its
    // tables have loaded.
    window.sessionStorage.setItem(
      `payverge_print_qr_on_open_${businessId}`,
      "1",
    );
    window.localStorage.setItem(qrOpenedKey(businessId), "1");
    onNavigateToTab("tables");
  };

  const guestPageHref = firstTableCode
    ? `/t/${encodeURIComponent(firstTableCode)}`
    : undefined;

  const paymentRow = status.steps.payment.done ? null : (
    <GuideRow
      label={t("steps.payment")}
      hint={t(
        cardProviders?.length === 0
          ? "optional.paymentHintCashOnly"
          : "optional.paymentHint",
      )}
      state="todo"
      expanded={paymentChooserOpen}
      onSelect={() => {
        trackStep(
          "onboarding_step_clicked",
          locale,
          "payment",
          activationStartedAtRef.current,
        );
        setPaymentChooserOpen((open) => !open);
      }}
    >
      {paymentChooserOpen ? (
        <PaymentChooser
          cardProviders={cardProviders}
          country={country}
          cryptoAvailable={cryptoAvailable}
          hasSettlementAddress={Boolean(
            status.steps.payment.has_settlement_address,
          )}
          t={t}
          onNavigateToTab={(tab) => goToStep("payment", tab)}
        />
      ) : null}
    </GuideRow>
  );

  // Anything already done is left out: this list only offers.
  const renderOptional = () => {
    if (isManager) return null;
    const inviteSent =
      status.steps.staff.count === 0 && (status.pending_invites ?? 0) > 0;
    const showStaff = inviteSent || !status.steps.staff.done;
    const showLayout = status.steps.tables.done && !status.steps.layout?.done;
    if (!paymentRow && !showStaff && !showLayout) return null;
    return (
      <div className="mt-5 border-t border-warm-200 pt-4">
        <h3 className="px-2 text-sm font-semibold text-ink-700">
          {t("optional.title")}
        </h3>
        <ul className="mt-1">
          {paymentRow}
          {showStaff ? (
            <GuideRow
              label={t("steps.staff")}
              hint={t(
                inviteSent ? "optional.inviteSent" : "optional.staffHint",
              )}
              state={inviteSent ? "unknown" : "todo"}
              onSelect={() => goToStep("staff", "staff")}
            />
          ) : null}
          {showLayout ? (
            <GuideRow
              label={tSpaces("onboarding.layoutStep")}
              hint={tSpaces("onboarding.layoutStepHint")}
              state="todo"
              onSelect={() => goToStep("layout", "tables?tablesView=spaces")}
              testId="onboarding-layout-step"
            />
          ) : null}
        </ul>
      </div>
    );
  };

  const closeButton = (
    <button
      type="button"
      onClick={handleDismiss}
      aria-label={t("celebration.dismiss")}
      className={`${btnGhostIcon} -mr-2 -mt-2 flex-shrink-0`}
    >
      <X className="h-4 w-4" aria-hidden="true" />
    </button>
  );

  const renderSetup = () => {
    const nextStep = missing[0];
    const steps = REQUIRED_STEPS.filter(
      (step) => !managerTabs || managerTabs.includes(TAB_MAP[step]),
    );
    return (
      <section aria-labelledby="setup-guide-title" className={cardClass}>
        <OnboardingStepView
          locale={locale}
          step={nextStep}
          startedAtMs={activationStartedAtRef.current}
        />
        <h2
          id="setup-guide-title"
          className="px-2 text-lg font-semibold leading-tight text-ink-950"
        >
          {t(countKey("incomplete.stepsLeft", missing.length), {
            count: missing.length,
          })}
        </h2>
        <ul className="mt-3">
          {steps.map((step) => {
            const state = status.steps[step].done ? "done" : "todo";
            return (
              <GuideRow
                key={step}
                label={t(`steps.${step}`)}
                state={state}
                stateLabel={stateLabel(state)}
                onSelect={() => goToStep(step, TAB_MAP[step])}
              />
            );
          })}
        </ul>
        <div className="mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 px-2">
          <button
            type="button"
            data-testid="setup-guide-next"
            onClick={() => goToStep(nextStep, TAB_MAP[nextStep])}
            className={btnPrimary}
          >
            {t(`steps.${nextStep}`)}
          </button>
          <button
            type="button"
            onClick={handleHideForToday}
            className={linkButton}
          >
            {t("incomplete.hideForToday")}
          </button>
        </div>
        {renderOptional()}
      </section>
    );
  };

  const renderService = () => {
    const progress = resolveServiceProgress(status, {
      qrOpened: readFlag(qrOpenedKey(businessId)),
      ordersAwaitingApproval,
    });
    // No table code to open: the codes themselves are on the Tables tab.
    const orderTarget = guestPageHref
      ? { href: guestPageHref }
      : { onSelect: () => onNavigateToTab("tables") };
    const mainButton: Record<ServiceStepId, React.ReactNode> = {
      print: (
        <button
          type="button"
          data-testid="setup-guide-next"
          onClick={openPrintSheet}
          className={btnPrimary}
        >
          {t("celebration.printCta")}
        </button>
      ),
      order: guestPageHref ? (
        <a
          href={guestPageHref}
          target="_blank"
          rel="noopener noreferrer"
          data-testid="setup-guide-next"
          className={btnPrimary}
        >
          {t("service.order")}
        </a>
      ) : (
        <button
          type="button"
          data-testid="setup-guide-next"
          onClick={() => onNavigateToTab("tables")}
          className={btnPrimary}
        >
          {t("celebration.cta")}
        </button>
      ),
      approve: (
        <button
          type="button"
          data-testid="setup-guide-next"
          onClick={() => onNavigateToTab("kitchen")}
          className={btnPrimary}
        >
          {t("service.approve")}
        </button>
      ),
      pay: (
        <button
          type="button"
          data-testid="setup-guide-next"
          onClick={() => onNavigateToTab("bills")}
          className={btnPrimary}
        >
          {t("service.pay")}
        </button>
      ),
    };
    return (
      <section aria-labelledby="setup-guide-title" className={cardClass}>
        <div className="flex items-start justify-between gap-3 pl-2">
          <div className="min-w-0">
            <h2
              id="setup-guide-title"
              className="text-lg font-semibold leading-tight text-ink-950"
            >
              {t("celebration.title")}
            </h2>
            <p className="mt-1 text-sm leading-6 text-ink-600">
              {t("celebration.subtitle", { businessName })}
            </p>
          </div>
          {closeButton}
        </div>
        <h3 className="mt-4 px-2 text-sm font-semibold text-ink-700">
          {t("service.title")}
        </h3>
        <ol className="mt-1">
          <GuideRow
            label={t("service.order")}
            hint={
              progress.order === "done" ? undefined : t("service.orderHint")
            }
            state={progress.order}
            stateLabel={stateLabel(progress.order)}
            {...orderTarget}
          />
          <GuideRow
            label={t("service.approve")}
            state={progress.approve}
            stateLabel={stateLabel(progress.approve)}
            onSelect={() => onNavigateToTab("kitchen")}
          />
          <GuideRow
            label={t("service.pay")}
            state={progress.pay}
            stateLabel={stateLabel(progress.pay)}
            onSelect={() => onNavigateToTab("bills")}
          />
        </ol>
        <div className="mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 px-2">
          {mainButton[progress.next]}
          {guestPageHref && progress.next === "print" ? (
            <a
              href={guestPageHref}
              target="_blank"
              rel="noopener noreferrer"
              className={linkButton}
            >
              {t("celebration.previewCta")}
            </a>
          ) : null}
        </div>
        {paymentRow || dashboardUrl ? (
          <div className="mt-5 border-t border-warm-200 pt-3">
            {paymentRow ? <ul>{paymentRow}</ul> : null}
            {dashboardUrl ? (
              <div className="px-2">
                <DashboardAddress url={dashboardUrl} t={t} />
              </div>
            ) : null}
          </div>
        ) : null}
      </section>
    );
  };

  // On a later day, "today's only bill" is not the first one.
  const paidToday = () =>
    window.localStorage.getItem(unpaidDayKey(businessId)) ===
    new Date().toDateString();

  const renderPaid = () => (
    <section aria-labelledby="setup-guide-title" className={cardClass}>
      <div className="flex items-start justify-between gap-3 pl-2">
        <h2
          id="setup-guide-title"
          className="min-w-0 text-lg font-semibold leading-tight text-ink-950"
        >
          {firstPaymentAmount && paidToday()
            ? t("paid.titleAmount", { amount: firstPaymentAmount })
            : t("paid.title")}
        </h2>
        {closeButton}
      </div>
      <p className="mt-1 px-2 text-sm leading-6 text-ink-600">
        {t("paid.body")}
      </p>
      {renderOptional()}
    </section>
  );

  const renderComplete = () => (
    <section aria-labelledby="setup-guide-title" className={cardClass}>
      <h2
        id="setup-guide-title"
        className="px-2 text-lg font-semibold leading-tight text-ink-950"
      >
        {t("complete.title")}
      </h2>
      <ul className="mt-3">
        {REQUIRED_STEPS.map((step) => (
          <GuideRow
            key={step}
            label={t(`steps.${step}`)}
            state="done"
            stateLabel={stateLabel("done")}
          />
        ))}
      </ul>
      <div className="mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 px-2">
        <button type="button" onClick={openPrintSheet} className={btnSecondary}>
          {t("celebration.printCta")}
        </button>
        {guestPageHref ? (
          <a
            href={guestPageHref}
            target="_blank"
            rel="noopener noreferrer"
            className={linkButton}
          >
            {t("celebration.previewCta")}
          </a>
        ) : null}
        <button
          type="button"
          onClick={() => setForceShow(false)}
          className={linkButton}
        >
          {t("complete.close")}
        </button>
      </div>
      {renderOptional()}
    </section>
  );

  return (
    <>
      {loadState === "error" && !isManager ? (
        <div
          role="alert"
          className="mb-3 rounded-xl border border-amber-200 bg-amber-50 p-3 text-sm text-ink-700"
        >
          {t("recovery.refreshError")}{" "}
          <button
            type="button"
            onClick={() => setRetryKey((key) => key + 1)}
            className={linkButton}
          >
            {t("recovery.retry")}
          </button>
        </div>
      ) : null}
      {completionState === "error" ? (
        <div
          role="alert"
          className="mb-3 rounded-xl border border-amber-200 bg-amber-50 p-3 text-sm text-ink-700"
        >
          {t("recovery.completionError")}{" "}
          <button
            type="button"
            onClick={() => void saveCompletion()}
            className={linkButton}
          >
            {t("recovery.retryCompletion")}
          </button>
        </div>
      ) : null}
      {view === "setup"
        ? renderSetup()
        : view === "service"
          ? renderService()
          : view === "paid"
            ? renderPaid()
            : view === "complete"
              ? renderComplete()
              : null}
    </>
  );
}
