"use client";

import React, { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { AlertCircle, X } from "lucide-react";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import { isolateBidi } from "@/utils/guestCurrencyFormatter";
import { guestCancelReason } from "./orderCancelReason";
import type { GuestOrderDish, GuestOrderRow } from "./useGuestOrderStatus";

const STEPS: Record<string, { index: number; labelKey: string }> = {
  pending: { index: 0, labelKey: "orders.statusSent" },
  approved: { index: 1, labelKey: "orders.statusAccepted" },
  in_kitchen: { index: 2, labelKey: "orders.statusInKitchen" },
  ready: { index: 3, labelKey: "orders.statusReady" },
};

interface GuestOrderStripProps {
  rows: GuestOrderRow[];
  onDismiss: (row: GuestOrderRow) => void;
  /** Where the whole bill is. Left out when there is no bill to look at. */
  billHref?: string;
  /** Dish names in the guest's language, by menu item id. */
  dishNames?: ReadonlyMap<string, { name: string }>;
  /** More lines than this are left to the bill page. */
  maxRows?: number;
  className?: string;
}

/**
 * What happens to the guest's orders, where they are looking: sent, accepted,
 * in the kitchen, ready, or refused and why. A line stays until its order moves
 * on or the guest puts it away. Screen readers hear every change once.
 */
export default function GuestOrderStrip({
  rows,
  onDismiss,
  billHref,
  dishNames,
  maxRows = 2,
  className = "",
}: GuestOrderStripProps) {
  const { t } = useGuestTranslation();
  const headline = (row: GuestOrderRow) =>
    row.rejected
      ? t(
          row.rejected === "not_accepted"
            ? "orders.notAccepted"
            : "orders.cancelledByRestaurant",
        )
      : t(STEPS[row.status]?.labelKey ?? STEPS.pending.labelKey);
  const dishes = (list: GuestOrderDish[]) =>
    list
      .map((dish) =>
          isolateBidi(
            `${dish.quantity} × ${dishNames?.get(dish.menuItemId)?.name || dish.name}`,
          ),
      )
      .join(", ");

  // Only news is announced: what this phone already showed is not repeated.
  const [announcement, setAnnouncement] = useState("");
  const announcedRef = useRef(new Map<number, string>());
  const signature = rows.map(({ id, status }) => `${id}:${status}`).join(",");
  const describeRef = useRef<(row: GuestOrderRow) => string>(() => "");
  describeRef.current = (row) =>
    [
      `${headline(row)}: ${dishes(row.dishes)}`,
      row.reason
        ? `${t("orders.cancelReasonLabel")}: ${guestCancelReason(row.reason, t)}`
        : "",
    ]
      .filter(Boolean)
      .join(". ");
  const rowsRef = useRef(rows);
  rowsRef.current = rows;
  useEffect(() => {
    const news = rowsRef.current.filter(
      ({ id, status }) => announcedRef.current.get(id) !== status,
    );
    // An order this page already showed moved on. The first look at a page is no
    // reason to vibrate: the guest goes between the menu, the table and the bill.
    const matters = news.some(
      (row) =>
        announcedRef.current.has(row.id) &&
        (row.rejected || row.status === "ready"),
    );
    for (const { id, status } of rowsRef.current) {
      announcedRef.current.set(id, status);
    }
    if (news.length === 0) return;
    setAnnouncement(news.map((row) => describeRef.current(row)).join(". "));
    if (
      matters &&
      typeof navigator !== "undefined" &&
      typeof navigator.vibrate === "function"
    ) {
      navigator.vibrate(200);
    }
  }, [signature]);

  const shown = rows.slice(0, maxRows);
  return (
    <>
      {/* Always mounted: a live region added together with its text is skipped
          by some screen readers. */}
      <p role="status" aria-live="polite" className="sr-only">
        {announcement}
      </p>
      {shown.length > 0 ? (
        <section
          aria-label={t("menu.yourOrder")}
          data-testid="guest-order-strip"
          tabIndex={-1}
          className={`overflow-hidden rounded-2xl border border-warm-200 bg-white shadow-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-brand ${className}`}
        >
          <ul className="divide-y divide-warm-200/70">
            {shown.map((row) => {
              const step = STEPS[row.status] ?? STEPS.pending;
              return (
                <li
                  key={row.id}
                  data-testid={
                    row.rejected ? "guest-order-rejected" : "guest-order-progress"
                  }
                  className={`flex flex-wrap items-center justify-end gap-x-2 py-1 pe-1 ps-4 ${
                    row.rejected ? "bg-rose-50" : ""
                  }`}
                >
                  <div className="min-w-[7rem] flex-1 py-1.5">
                    <p
                      className={`flex items-center gap-1.5 text-sm font-semibold ${
                        row.rejected ? "text-rose-800" : "text-ink-900"
                      }`}
                    >
                      {row.rejected ? (
                        <AlertCircle
                          className="h-4 w-4 flex-shrink-0"
                          strokeWidth={2}
                          aria-hidden
                        />
                      ) : null}
                      {headline(row)}
                    </p>
                    <p
                      dir="auto"
                      className={`text-xs text-ink-600 rtl:[text-align:right] ${row.rejected ? "" : "truncate"}`}
                    >
                      {dishes(row.dishes)}
                    </p>
                    {row.reason ? (
                      <p className="mt-0.5 text-xs text-rose-800">
                        {t("orders.cancelReasonLabel")}:{" "}
                        {guestCancelReason(row.reason, t)}
                      </p>
                    ) : null}
                    {row.rejected ? null : (
                      <div className="mt-1.5 flex gap-1" aria-hidden>
                        {Object.values(STEPS).map(({ index }) => (
                          <span
                            key={index}
                            className={`h-1 flex-1 rounded-full ${
                              index <= step.index ? "bg-brand" : "bg-warm-200"
                            }`}
                          />
                        ))}
                      </div>
                    )}
                  </div>
                  {billHref ? (
                    <Link
                      prefetch={false}
                      href={billHref}
                      className="inline-flex min-h-11 flex-shrink-0 items-center rounded-lg px-2 text-xs font-semibold text-brand hover:text-brand-dark"
                    >
                      {t("menu.viewBill")}
                    </Link>
                  ) : null}
                  <button
                    type="button"
                    onClick={() => onDismiss(row)}
                    aria-label={`${t("serviceCall.dismiss")}: ${headline(row)}`}
                    className="flex h-11 w-11 flex-shrink-0 items-center justify-center rounded-lg text-ink-500 hover:bg-warm-100 hover:text-ink-700"
                  >
                    <X className="h-4 w-4" strokeWidth={1.75} aria-hidden />
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
      ) : null}
    </>
  );
}
