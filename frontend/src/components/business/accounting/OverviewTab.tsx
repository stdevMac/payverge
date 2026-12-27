"use client";

import React, { useMemo } from "react";
import type { Locale } from "@/i18n/localeRegistry";
import {
  useProfitLoss,
  useSummary,
  useTimeseries,
} from "@/hooks/accounting/useAccountingQueries";
import { useCostHealth } from "@/hooks/accounting/useCostHealth";
import { combineCostHealthCoverage } from "./dishRecipeCoverage";
import { useDishRecipeCoverage } from "./useDishRecipeCoverage";
import { PremiumPanel } from "../premium";
import { LoadErrorBanner, type AccountingDashboardTab } from "./accountingShared";
import { useCategoryLabels } from "./useCategoryLabels";
import CategoryBreakdown from "./CategoryBreakdown";
import NeedsAttentionStrip from "./NeedsAttentionStrip";
import RecentActivity, { type ActivityItem } from "./RecentActivity";
import { formatDay } from "@/components/business/accounting/format";
import { Metric, isAllZeroSeries } from "@/components/ui/Metric";

export type OverviewTabProps = {
  businessId: string | number;
  start: string;
  end: string;
  locale: Locale;
  t: (key: string, params?: Record<string, string | number>) => string;
  tWith: (key: string, replacements: Record<string, string | number>) => string;
  fmtMoney: (value: number, currency: string) => string;
  /** The venue's currency, for when no statement has loaded. */
  currency?: string;
  activityItems: ActivityItem[];
  formatOccurredAt: (iso: string) => string;
  onSubTabChange?: (tab: AccountingDashboardTab) => void;
};

function moneyState(value: number | undefined) {
  return value === undefined
    ? ({ state: "empty" } as const)
    : ({ state: "ok", value } as const);
}

function OverviewKpiTile({
  label,
  value,
  currency,
  formatMoney,
  series,
}: {
  label: string;
  /** Undefined while the figure is unknown: shown as a dash, never as zero. */
  value: number | undefined;
  currency: string;
  formatMoney: (value: number, currency: string) => string;
  series?: number[];
}) {
  // All-zero series used to draw a flat sparkline against a fabricated 0..1
  // scale — Metric suppresses that and keeps tone honest for zeros.
  const liveSeries =
    series && series.length > 1 && !isAllZeroSeries(series) ? series : undefined;
  return (
    <PremiumPanel className="px-4 py-3" withTexture={false}>
      <Metric
        label={label}
        {...moneyState(value)}
        format={(n) => formatMoney(n, currency)}
        series={liveSeries}
        size="md"
      />
    </PremiumPanel>
  );
}

function formatPct(
  fraction: number | null | undefined,
  emptyLabel: string,
): string {
  if (fraction == null || !Number.isFinite(fraction)) return emptyLabel;
  return `${Math.round(fraction * 100)}%`;
}

export default function OverviewTab({
  businessId,
  start,
  end,
  locale,
  t,
  tWith,
  fmtMoney,
  currency = "",
  activityItems,
  formatOccurredAt,
  onSubTabChange,
}: OverviewTabProps) {

  const range = useMemo(() => ({ start, end }), [start, end]);
  const summaryQuery = useSummary(businessId, range);
  const summary = summaryQuery.data;
  const { data: timeseries } = useTimeseries(businessId, range);
  // Net P/L + estimated COGS come from the P&L statement (single definition with
  // Reports). Summary keeps component totals only — no second derived net.
  const profitLossQuery = useProfitLoss(businessId, range, false);
  const pl = profitLossQuery.data?.current;
  const loadFailed = summaryQuery.isError || profitLossQuery.isError;

  const reportingCurrency = summary?.currency || pl?.currency || currency;
  const money = (value: number | undefined) =>
    value === undefined ? "—" : fmtMoney(value, reportingCurrency);
  const statementOr = (line?: number, total?: number) =>
    Number(line) || (total ?? (pl ? 0 : undefined));
  const { labelFor } = useCategoryLabels(businessId, t);
  const incomeSeries = useMemo(
    () => (timeseries?.series ?? []).map((p) => p.income),
    [timeseries],
  );
  const expenseSeries = useMemo(
    () => (timeseries?.series ?? []).map((p) => p.expense),
    [timeseries],
  );
  const payrollSeries = useMemo(
    () => (timeseries?.series ?? []).map((p) => p.payroll),
    [timeseries],
  );

  const netPnl = pl ? Number(pl.net) || 0 : undefined;
  const estimatedCogs = pl ? Number(pl.cogs) || 0 : undefined;
  const collectionGap = summary?.collection_gap;
  const netTone = (netPnl ?? 0) < 0 ? "danger" : "accent";

  // Collection-gap deep-link: pending fiscal receipts are the closest
  // Invoices filter to "open / uncollected work" (billed−collected has no
  // 1:1 unpaid-bill UI). Honored via AccountingTab invoicesInitialFilter.
  const collectionGapHref =
    "?tab=accounting&sub=outstanding";
  const analyticsHref = "?tab=analytics";

  // Compact Cost health strip — one server response with shared-denominator
  // food/labor/prime + status (never invent prime from food alone; never green 329%).
  // Full cards live on Analytics (CostAnalyticsSection).
  const { data: costHealth } = useCostHealth(businessId, range);
  const { data: dishCoverage } = useDishRecipeCoverage(businessId);
  const foodPct = costHealth?.foodPct ?? null;
  const laborPct = costHealth?.laborPct ?? null;
  const primePct = costHealth?.primePct ?? null;
  const costStatus = costHealth?.status ?? "insufficient_data";
  const costReason = costHealth?.reason;
  const recipeCoveragePct = costHealth?.recipeCoveragePct ?? null;
  const coverage = combineCostHealthCoverage(
    costHealth?.lowCoverage === true,
    dishCoverage,
  );
  const lowCoverage = coverage.lowCoverage;
  const coverageKind = coverage.kind;
  const coveragePctLabel =
    recipeCoveragePct != null && Number.isFinite(recipeCoveragePct)
      ? Math.round(recipeCoveragePct * 100)
      : null;

  const notEnoughData = t("overview.costHealthNotEnoughData");
  const implausibleLabel = t("overview.costHealthImplausible");
  const costEmptyLabel =
    costStatus === "implausible" ? implausibleLabel : notEnoughData;
  // Thin recipe mapping makes a low food% look "healthy" — amber, never emerald.
  const costPctClass =
    costStatus === "implausible"
      ? "text-rose-700"
      : lowCoverage
        ? "text-amber-800"
        : "text-ink-950";

  return (
    <div className="space-y-6">
      <NeedsAttentionStrip
        businessId={businessId}
        start={start}
        end={end}
        t={t}
        tWith={tWith}
        fmtMoney={fmtMoney}
      />

      {loadFailed ? (
        <LoadErrorBanner
          message={t("errors.loadSummary")}
          retryLabel={t("errors.retry")}
          onRetry={() => {
            if (summaryQuery.isError) void summaryQuery.refetch();
            if (profitLossQuery.isError) void profitLossQuery.refetch();
          }}
        />
      ) : null}

      {reportingCurrency ? (
        <p className="text-xs font-medium text-ink-500">
          {tWith("overview.currencyNote", { currency: reportingCurrency })}
        </p>
      ) : null}

      {/* 4 KPI tiles — Bill income · Other income · Expenses · Payroll. Two in a
          row until there is room for millions with their cents on one line. */}
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,16rem),1fr))] gap-3 xl:grid-cols-4">
        <OverviewKpiTile
          label={t("overview.kpi.billIncome")}
          value={summary?.auto_income_total}
          currency={reportingCurrency}
          formatMoney={fmtMoney}
          series={incomeSeries}
        />
        <OverviewKpiTile
          label={t("overview.kpi.otherIncome")}
          value={summary?.manual_income_total}
          currency={reportingCurrency}
          formatMoney={fmtMoney}
        />
        <OverviewKpiTile
          label={t("overview.kpi.expenses")}
          value={summary?.expense_total}
          currency={reportingCurrency}
          formatMoney={fmtMoney}
          series={expenseSeries}
        />
        <OverviewKpiTile
          label={t("overview.kpi.payroll")}
          value={summary?.payroll_total}
          currency={reportingCurrency}
          formatMoney={fmtMoney}
          series={payrollSeries}
        />
      </div>

      {/* Hero row — Net P&L + Collection gap */}
      <div className="grid gap-3 md:grid-cols-2">
        <PremiumPanel
          tone={netTone === "danger" ? "urgent" : "accent"}
          className="px-5 py-4"
          withTexture={false}
          data-testid="overview-net-pnl"
          data-tone={netTone}
        >
          <Metric
            label={t("overview.kpi.netProfitLoss")}
            {...moneyState(netPnl)}
            format={(n) => fmtMoney(n, reportingCurrency)}
            size="lg"
          />
          {lowCoverage ? (
            <p
              className="mt-2 text-[11px] leading-tight text-amber-800"
              data-testid="overview-net-cogs-caveat"
              data-coverage-kind={coverageKind}
            >
              {coverageKind === "dish" && dishCoverage
                ? tWith("overview.kpi.netCogsDishCaveat", {
                    mapped: dishCoverage.mapped,
                    total: dishCoverage.total,
                  })
                : coveragePctLabel != null
                  ? tWith("overview.kpi.netCogsCaveat", {
                      coverage: coveragePctLabel,
                    })
                  : t("overview.kpi.netCogsCaveatUnknown")}
            </p>
          ) : (
            <p className="mt-2 text-[11px] leading-tight text-ink-500">
              {t("overview.kpi.netIncludesEstimatedCogs")}
            </p>
          )}
        </PremiumPanel>

        <PremiumPanel
          as="a"
          href={collectionGapHref}
          tone="accent"
          interactive
          className="px-5 py-4"
          withTexture={false}
          data-testid="overview-collection-gap"
        >
          <Metric
            label={t("overview.kpi.collectionGap")}
            {...moneyState(collectionGap)}
            format={(n) => fmtMoney(n, reportingCurrency)}
            size="lg"
          />
          {/* Gap is range-created leftover remainings; Outstanding is as-of end (#222 / #770). */}
          <p className="mt-1 text-[11px] leading-tight text-ink-500">
            {t("overview.kpi.collectionGapHint")}
          </p>
          <p
            className="mt-0.5 text-[11px] leading-tight text-ink-500"
            data-testid="overview-collection-gap-scope"
          >
            {tWith("overview.kpi.collectionGapScope", {
              start: formatDay(start, locale),
              end: formatDay(end, locale),
            })}
          </p>
        </PremiumPanel>
      </div>

      {/* Compact Cost health line → Analytics */}
      <PremiumPanel
        as="a"
        href={analyticsHref}
        interactive
        className="px-5 py-4"
        withTexture={false}
        data-testid="overview-cost-health"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <p className="text-[11px] font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.costHealth")}
            </p>
            <div
              className="mt-2 flex flex-wrap items-baseline gap-x-4 gap-y-1 text-sm text-ink-800"
              data-cost-status={costStatus}
              data-cost-reason={costReason ?? undefined}
              data-low-coverage={lowCoverage ? "true" : "false"}
              data-coverage-kind={coverageKind}
              data-dish-mapped={dishCoverage?.mapped ?? undefined}
              data-dish-total={dishCoverage?.total ?? undefined}
            >
              <span>
                <span className="text-ink-500">{t("foodCost.cardLabel")}</span>{" "}
                <span
                  className={`font-semibold tabular-nums ${costPctClass}`}
                  data-testid="cost-health-food"
                >
                  {formatPct(foodPct, costEmptyLabel)}
                </span>
              </span>
              <span>
                <span className="text-ink-500">{t("laborCost.laborPctLabel")}</span>{" "}
                <span
                  className={`font-semibold tabular-nums ${costPctClass}`}
                  data-testid="cost-health-labor"
                >
                  {formatPct(laborPct, costEmptyLabel)}
                </span>
              </span>
              <span>
                <span className="text-ink-500">{t("laborCost.primeCostLabel")}</span>{" "}
                <span
                  className={`font-semibold tabular-nums ${
                    costStatus === "implausible" ? "text-rose-700" : costPctClass
                  }`}
                  data-testid="cost-health-prime"
                >
                  {formatPct(primePct, costEmptyLabel)}
                </span>
              </span>
            </div>
            {coverageKind === "dish" && dishCoverage ? (
              <p
                className="mt-2 text-[11px] leading-tight text-amber-800"
                data-testid="cost-health-coverage-caveat"
                data-coverage-kind="dish"
              >
                {tWith("overview.costHealthDishCoverageCaveat", {
                  mapped: dishCoverage.mapped,
                  total: dishCoverage.total,
                })}
              </p>
            ) : coverageKind === "sales" && coveragePctLabel != null ? (
              <p
                className="mt-2 text-[11px] leading-tight text-amber-800"
                data-testid="cost-health-coverage-caveat"
                data-coverage-kind="sales"
              >
                {tWith("overview.costHealthCoverageCaveat", {
                  coverage: coveragePctLabel,
                })}
              </p>
            ) : null}
          </div>
          <span className="shrink-0 text-sm font-medium text-brand-700">
            {t("overview.viewInAnalytics")}
          </span>
        </div>
      </PremiumPanel>

      {/* Income / expense category breakdowns */}
      <div className="grid gap-3 lg:grid-cols-2">
        <CategoryBreakdown
          title={t("overview.breakdown.incomeTitle")}
          items={summary?.income_breakdown ?? []}
          currency={reportingCurrency}
          formatMoney={fmtMoney}
          formatCategory={(category) => labelFor(category, "income")}
          emptyLabel={summary ? t("overview.breakdown.empty") : "—"}
          viewAllLabel={t("overview.viewAll")}
          onViewAll={
            onSubTabChange ? () => onSubTabChange("entries") : undefined
          }
        />
        <CategoryBreakdown
          title={t("overview.breakdown.expenseTitle")}
          items={summary?.expense_breakdown ?? []}
          currency={reportingCurrency}
          formatMoney={fmtMoney}
          formatCategory={(category) => labelFor(category, "expense")}
          emptyLabel={summary ? t("overview.breakdown.empty") : "—"}
          viewAllLabel={t("overview.viewAll")}
          onViewAll={
            onSubTabChange ? () => onSubTabChange("entries") : undefined
          }
        />
      </div>

      {/* P&L composition strip — same five inputs Reports sums into Net */}
      <PremiumPanel className="p-5" withTexture={false} data-testid="overview-pnl-composition">
        <h3 className="mb-4 text-lg font-semibold text-ink-950">
          {t("overview.reconciliation.title")}
        </h3>
        <p className="mb-3 text-xs text-ink-500">
          {t("overview.reconciliation.pnlHint")}
        </p>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))] gap-3 xl:grid-cols-3">
          <div className="rounded-2xl border border-warm-200/80 bg-warm-50/70 p-4">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.reconciliation.revenue")}
            </p>
            <p
              className="mt-2 break-words text-xl font-semibold tabular-nums text-ink-950"
              data-testid="overview-pnl-revenue"
            >
              {money(statementOr(pl?.revenue, summary?.auto_income_total))}
            </p>
          </div>
          <div className="rounded-2xl border border-warm-200/80 bg-warm-50/70 p-4">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.reconciliation.otherIncome")}
            </p>
            <p
              className="mt-2 break-words text-xl font-semibold tabular-nums text-ink-950"
              data-testid="overview-pnl-other-income"
            >
              {money(statementOr(pl?.other_income, summary?.manual_income_total))}
            </p>
          </div>
          <div className="rounded-2xl border border-warm-200/80 bg-warm-50/70 p-4">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.reconciliation.cogs")}
            </p>
            <p
              className="mt-2 break-words text-xl font-semibold tabular-nums text-ink-950"
              data-testid="overview-pnl-cogs"
            >
              {money(estimatedCogs)}
            </p>
            <p
              className={`mt-1 text-[11px] leading-tight ${
                lowCoverage ? "text-amber-800" : "text-ink-500"
              }`}
              data-testid="overview-pnl-cogs-hint"
            >
              {coverageKind === "dish" && dishCoverage
                ? tWith("overview.reconciliation.cogsDishHint", {
                    mapped: dishCoverage.mapped,
                    total: dishCoverage.total,
                  })
                : lowCoverage && coveragePctLabel != null
                  ? tWith("overview.reconciliation.cogsCoverageHint", {
                      coverage: coveragePctLabel,
                    })
                  : t("overview.reconciliation.cogsHint")}
            </p>
          </div>
          <div className="rounded-2xl border border-warm-200/80 bg-warm-50/70 p-4">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.reconciliation.labor")}
            </p>
            <p
              className="mt-2 break-words text-xl font-semibold tabular-nums text-ink-950"
              data-testid="overview-pnl-labor"
            >
              {money(statementOr(pl?.labor, summary?.payroll_total))}
            </p>
          </div>
          <div className="rounded-2xl border border-warm-200/80 bg-warm-50/70 p-4">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.reconciliation.opex")}
            </p>
            <p
              className="mt-2 break-words text-xl font-semibold tabular-nums text-ink-950"
              data-testid="overview-pnl-opex"
            >
              {money(statementOr(pl?.opex, summary?.expense_total))}
            </p>
          </div>
          <div className="rounded-2xl border border-warm-200/80 bg-warm-50/70 p-4">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-ink-500">
              {t("overview.reconciliation.billed")}
            </p>
            <p className="mt-2 break-words text-xl font-semibold tabular-nums text-ink-950">
              {money(summary?.billed_total)}
            </p>
            <p className="mt-1 text-[11px] text-ink-500">
              {t("overview.reconciliation.collected")}:{" "}
              {money(summary?.collected_total)}
            </p>
            <p className="mt-0.5 text-[11px] text-ink-500">
              {t("overview.reconciliation.paidRuns")}:{" "}
              {summary ? summary.payroll_summary?.paid_runs || 0 : "—"}
            </p>
          </div>
        </div>
      </PremiumPanel>

      {/* Recent activity — full-width (rail removed) */}
      <RecentActivity
        items={activityItems}
        emptyLabel={t("activity.empty")}
        title={t("activity.title")}
        formatOccurredAt={formatOccurredAt}
      />
    </div>
  );
}
