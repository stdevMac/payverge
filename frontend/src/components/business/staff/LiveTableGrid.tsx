"use client";

import React from "react";
import { Bell, Users, Clock } from "lucide-react";
import type { Table, TableWithStatus } from "@/api/business";
import { humanizeDurationMinutes } from "@/utils/humanizeDuration";

export interface ActiveBillInfo {
  count: number;
  oldest_bill_id: number;
  oldest_minutes: number;
}

interface LiveTableGridProps {
  tables: Table[];
  activeBillsByTableId: Record<number, ActiveBillInfo | undefined>;
  /**
   * Floor status from `/tables/status`. It also covers tables held by kitchen
   * tickets or a reservation, so it wins over the bill list when given. A table
   * missing from it has no known status and shows none.
   */
  statusByTableId?: Record<number, TableWithStatus["status"] | undefined>;
  /** Tables whose food waits at the kitchen. */
  readyTableIds?: ReadonlySet<number>;
  onStartNewOrder: (tableId: number) => void;
  t: (key: string, params?: Record<string, string | number>) => string;
}

export default function LiveTableGrid({
  tables,
  activeBillsByTableId,
  statusByTableId,
  readyTableIds,
  onStartNewOrder,
  t,
}: LiveTableGridProps) {
  if (!tables.length) {
    return (
      <div className="rounded-2xl border border-dashed border-warm-200 bg-warm-50 p-10 text-center">
        <p className="text-label uppercase text-ink-500 mb-2">
          {t("tableGrid.emptyLabel")}
        </p>
        <h3 className="font-title text-heading-md text-ink-900 mb-2">
          {t("tableGrid.emptyTitle")}
        </h3>
        <p className="text-body-sm text-ink-600">{t("tableGrid.emptyHelp")}</p>
      </div>
    );
  }

  return (
    <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-3">
      {tables.map((table) => {
        const bill = activeBillsByTableId[table.id];
        const isReady = readyTableIds?.has(table.id) ?? false;
        const status = isReady
          ? "occupied"
          : statusByTableId
          ? statusByTableId[table.id]
          : bill
            ? "occupied"
            : "available";
        const isOccupied = status === "occupied";
        const ageLabel = bill
          ? humanizeDurationMinutes(bill.oldest_minutes)
          : "";
        return (
          <button
            key={table.id}
            type="button"
            onClick={() => onStartNewOrder(table.id)}
            className={`relative flex flex-col items-start gap-2 rounded-2xl border p-4 text-left transition-all ${
              isReady
                ? "border-emerald-600 bg-emerald-50 hover:border-emerald-700"
                : isOccupied
                ? "border-brand/30 bg-brand/5 hover:border-brand/50"
                : "border-warm-200 bg-white hover:border-warm-300 hover:-translate-y-0.5"
            }`}
          >
            <div className="flex w-full items-center justify-between gap-2">
              <span className="min-w-0 break-words font-title text-heading-md text-ink-950">
                {table.name}
              </span>
              <span className="shrink-0 text-label uppercase text-ink-500">
                {status ? t(`tableGrid.${status}`) : null}
              </span>
            </div>
            <div className="flex items-center gap-4 text-body-sm text-ink-600">
              <span className="inline-flex items-center gap-1">
                <Users className="w-3.5 h-3.5" />
                {table.capacity}
              </span>
              {isOccupied && bill ? (
                <span className="inline-flex items-center gap-1 text-brand">
                  <Clock className="w-3.5 h-3.5" />
                  {bill.count > 1
                    ? t("tableGrid.multipleBills", {
                        count: bill.count,
                        oldest: ageLabel,
                      })
                    : t("tableGrid.minutesOpen", { n: ageLabel })}
                </span>
              ) : null}
            </div>
            {isReady ? (
              <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-700 px-2.5 py-1 text-sm font-semibold text-white">
                <Bell className="h-3.5 w-3.5" aria-hidden="true" />
                {t("tableGrid.ready")}
              </span>
            ) : null}
            <span className="mt-1 text-xs font-semibold text-brand">
              {isOccupied ? t("tableGrid.addItems") : t("tableGrid.startOrder")} →
            </span>
          </button>
        );
      })}
    </div>
  );
}
