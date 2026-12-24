import React from "react";
import Link from "next/link";
import { ChevronRight, ExternalLink, QrCode } from "lucide-react";
import { StatusChip } from "@/components/ui/StatusChip";
import { btnSecondary } from "@/components/ui/buttonStyles";
import TableHostActions from "./TableHostActions";
import { useTableRowLabels, type TableRowProps } from "./TableRow";

/** One table on a phone, where the ten-column list does not fit. */
export default function TableCard({
  table,
  onSelect,
  currency = "USD",
  businessTimezone = null,
  businessId,
  hostTargets = [],
  onHostActionComplete,
}: TableRowProps) {
  const {
    tString,
    statusLabel,
    billText,
    openBillHref,
    reservationTimeLabel,
    nextReservationLabel,
  } = useTableRowLabels(table, currency, businessTimezone);

  const linkClass =
    "inline-flex min-h-11 items-center text-sm font-medium text-ink-700 underline decoration-warm-300 underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand rounded";

  return (
    <li
      data-testid="table-card"
      className={`rounded-xl border border-warm-200 p-4 ${
        table.is_active ? "bg-white" : "bg-warm-50/60"
      }`}
    >
      <div className="flex items-center justify-between gap-3">
        <button
          type="button"
          onClick={() => onSelect(table)}
          className="-my-1 flex min-h-11 min-w-0 items-center gap-1 rounded text-left text-base font-medium text-ink-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand"
        >
          <span className="truncate">{table.name}</span>
          <ChevronRight className="h-4 w-4 shrink-0 text-ink-400" aria-hidden />
        </button>
        <div className="flex shrink-0 items-center gap-1">
          {table.is_active ? (
            <StatusChip kind="table" status={table.status} labelOverride={statusLabel} />
          ) : (
            <StatusChip tone="neutral" label={tString("tableStatus.inactive")} />
          )}
          {businessId != null && onHostActionComplete ? (
            <span className="-mr-2">
              <TableHostActions
                businessId={businessId}
                table={table}
                targets={hostTargets}
                onChanged={onHostActionComplete}
                nextReservationTime={nextReservationLabel}
                tString={tString}
              />
            </span>
          ) : null}
        </div>
      </div>

      <p className="text-sm text-ink-600">
        {table.capacity > 0
          ? tString(table.capacity === 1 ? "card.seats_one" : "card.seats_other", {
              count: table.capacity,
            })
          : null}
        {table.is_active && reservationTimeLabel ? (
          <span className="text-amber-800">
            {" · "}
            {tString("nextReservation", { time: reservationTimeLabel })}
          </span>
        ) : null}
      </p>

      {openBillHref ? (
        <Link href={openBillHref} className={linkClass}>
          {billText}
        </Link>
      ) : table.status === "occupied" ? (
        <Link href="?tab=kitchen&kitchenStatus=all" className={linkClass}>
          {tString("inKitchenLeftover")}
        </Link>
      ) : null}

      <div className="mt-3 flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={() => onSelect(table)}
          aria-label={tString("card.showQrAria", { name: table.name })}
          className={btnSecondary}
        >
          <QrCode className="h-4 w-4" aria-hidden />
          {tString("card.showQr")}
        </button>
        {table.is_active ? (
          <a
            href={`/t/${table.table_code}`}
            target="_blank"
            rel="noopener noreferrer"
            aria-label={tString("openPreviewAria", { name: table.name })}
            className={btnSecondary}
          >
            <ExternalLink className="h-4 w-4" aria-hidden />
            {tString("card.seeAsGuest")}
          </a>
        ) : null}
      </div>
    </li>
  );
}
