"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { Button, Chip, Input, Skeleton } from "@nextui-org/react";
import { AlertCircle, CalendarRange } from "lucide-react";
import {
  deliveryApi,
  type DeliveryOrder,
  type DeliveryStatus,
} from "@/api/delivery";
import { useDeliveryBusiness } from "./useDeliveryQueries";
import { useToast } from "@/contexts/ToastContext";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import { businessDateKey, formatBusinessTime } from "@/utils/businessTime";
import { isPinEntryCancelled, useWithManagerPin } from "../managerPin";
import OrderDetailDrawer from "./dispatch/OrderDetailDrawer";
import {
  DISPATCH_TERMINAL_STATUSES,
  DISPATCH_PAGE_SIZE,
  businessDayStartISO,
  deliveryChangedAt,
} from "./dispatchBoardLoad";

interface DeliveryHistoryProps {
  businessId: number;
}

const DEFAULT_RANGE_DAYS = 7;

const HISTORY_STATUSES: Array<DeliveryStatus | "all"> = [
  "all",
  "delivered",
  "cancelled",
  "failed",
];

/**
 * History board segment: terminal deliveries with date-range + status filters
 * and offset pagination against the existing list endpoint. Rows open the same
 * OrderDetailDrawer as the live dispatch board.
 */
export default function DeliveryHistory({ businessId }: DeliveryHistoryProps) {
  const { showError, showSuccess } = useToast();
  const { locale } = useSimpleLocale();
  const { withManagerPin } = useWithManagerPin();
  const tString = useCallback(
    (key: string, vars?: Record<string, string>): string => {
      const result = getTranslation(`deliverySettings.${key}`, locale);
      let val = Array.isArray(result) ? result[0] || key : (result as string);
      if (typeof val !== "string") return key;
      if (vars) {
        Object.entries(vars).forEach(([k, v]) => {
          val = val.replace(`{${k}}`, v);
        });
      }
      return val;
    },
    [locale],
  );

  // Shared React Query business read — same key as the other Delivery sub-tabs.
  const { data: business, isLoading: businessLoading } =
    useDeliveryBusiness(businessId);
  const currency = business?.default_currency || "USD";
  const timezone = business?.timezone || null;

  // Days are the restaurant's, not the device's. Null means "not edited yet",
  // so the defaults follow the business timezone once it is known.
  const [fromEdit, setFromDate] = useState<string | null>(null);
  const [toEdit, setToDate] = useState<string | null>(null);
  const fromDate =
    fromEdit ??
    businessDateKey(Date.now() - DEFAULT_RANGE_DAYS * 86_400_000, timezone);
  const toDate = toEdit ?? businessDateKey(Date.now(), timezone);
  const [status, setStatus] = useState<DeliveryStatus | "all">("all");
  const [offset, setOffset] = useState(0);
  const [orders, setOrders] = useState<DeliveryOrder[]>([]);
  const [total, setTotal] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const requestIdRef = useRef(0);
  const [detailId, setDetailId] = useState<number | null>(null);

  const load = useCallback(async () => {
    const since = businessDayStartISO(fromDate, timezone);
    // Exclusive end: the start of the business day after `toDate`.
    const until = businessDayStartISO(toDate, timezone, 1);
    // Wait for the timezone, and for a date that is still being typed.
    if (businessLoading || !since || !until) return;
    const requestId = ++requestIdRef.current;
    setLoading(true);
    try {
      const result = await deliveryApi.getBusinessDeliveries(businessId, {
        status: status === "all" ? DISPATCH_TERMINAL_STATUSES : [status],
        since,
        until,
        limit: DISPATCH_PAGE_SIZE,
        offset,
      });
      if (requestId !== requestIdRef.current) return;
      const deliveries = result.deliveries ?? [];
      setOrders(deliveries);
      setTotal(result.total ?? deliveries.length);
      setHasMore(Boolean(result.has_more));
      setLoadError(false);
    } catch {
      if (requestId !== requestIdRef.current) return;
      setOrders([]);
      setTotal(0);
      setHasMore(false);
      setLoadError(true);
    } finally {
      if (requestId === requestIdRef.current) setLoading(false);
    }
  }, [businessId, businessLoading, timezone, fromDate, toDate, status, offset]);

  useEffect(() => {
    void load();
  }, [load]);

  // Reset offset when filters change.
  useEffect(() => {
    setOffset(0);
  }, [fromDate, toDate, status]);

  return (
    <section
      aria-labelledby="delivery-history-heading"
      className="space-y-4"
      data-testid="delivery-history"
    >
      <div className="flex items-center gap-2">
        <CalendarRange className="h-5 w-5 text-brand" />
        <h2
          id="delivery-history-heading"
          className="font-title text-heading-sm text-ink-900"
        >
          {tString("dispatch.history.title")}
        </h2>
      </div>
      <p className="text-sm text-ink-600">{tString("dispatch.history.subtitle")}</p>

      <div className="flex flex-wrap items-end gap-3">
        <Input
          type="text"
          label={tString("dispatch.history.from")}
          placeholder="YYYY-MM-DD"
          value={fromDate}
          onValueChange={setFromDate}
          className="max-w-[160px]"
          data-testid="history-from"
        />
        <Input
          type="text"
          label={tString("dispatch.history.to")}
          placeholder="YYYY-MM-DD"
          value={toDate}
          onValueChange={setToDate}
          className="max-w-[160px]"
          data-testid="history-to"
        />
        <div
          className="flex flex-wrap gap-2"
          role="tablist"
          aria-label={tString("dispatch.history.statusFilter")}
        >
          {HISTORY_STATUSES.map((key) => {
            const isActive = status === key;
            const label =
              key === "all"
                ? tString("dispatch.filters.all")
                : tString(`dispatch.filters.${key}`);
            return (
              <button
                key={key}
                role="tab"
                type="button"
                aria-selected={isActive}
                onClick={() => setStatus(key)}
                className="focus:outline-none focus-visible:ring-2 focus-visible:ring-brand rounded-full"
              >
                <Chip
                  variant={isActive ? "solid" : "flat"}
                  color={isActive ? "primary" : "default"}
                  classNames={{ base: "cursor-pointer" }}
                >
                  {label}
                </Chip>
              </button>
            );
          })}
        </div>
      </div>

      {loading ? (
        <div className="space-y-2">
          {[1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-16 w-full rounded-xl" />
          ))}
        </div>
      ) : loadError ? (
        <div
          role="alert"
          data-testid="history-load-error"
          className="flex flex-col items-center gap-3 rounded-xl border border-red-200 bg-red-50 p-6 text-center"
        >
          <AlertCircle className="h-6 w-6 text-red-400" aria-hidden="true" />
          <p className="text-sm text-red-700">{tString("dispatch.loadError")}</p>
          <Button
            size="sm"
            color="danger"
            variant="flat"
            onPress={() => void load()}
          >
            {tString("dispatch.retry")}
          </Button>
        </div>
      ) : orders.length === 0 ? (
        <p
          className="rounded-xl border border-warm-200 bg-warm-50 p-6 text-center text-sm text-ink-600"
          data-testid="history-empty"
        >
          {tString("dispatch.history.empty")}
        </p>
      ) : (
        <ul className="space-y-2" data-testid="history-list">
          {orders.map((order) => (
            <li key={order.id}>
              <button
                type="button"
                data-testid={`history-row-${order.id}`}
                onClick={() => setDetailId(order.id)}
                className="flex w-full flex-wrap items-center justify-between gap-2 rounded-xl border border-warm-200 bg-white px-4 py-3 text-left transition-colors hover:border-brand/30 hover:bg-brand/5 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand"
              >
                <div>
                  <p className="font-medium text-ink-900">
                    #{order.delivery_number} · {order.customer_name}
                  </p>
                  <p className="text-xs text-ink-500">
                    {formatBusinessTime(
                      deliveryChangedAt(order),
                      locale,
                      timezone,
                      {
                        month: "short",
                        day: "numeric",
                        hour: "numeric",
                        minute: "2-digit",
                      },
                    )}
                  </p>
                </div>
                <Chip size="sm" variant="flat">
                  {tString(`dispatch.columns.${order.status}`) || order.status}
                </Chip>
              </button>
            </li>
          ))}
        </ul>
      )}

      <div className="flex items-center justify-between gap-2 text-sm text-ink-600">
        <span>
          {tString("dispatch.history.showing", {
            count: String(orders.length),
            total: String(total),
          })}
        </span>
        <div className="flex gap-2">
          <Button
            size="sm"
            variant="flat"
            isDisabled={offset === 0 || loading}
            onPress={() =>
              setOffset((o) => Math.max(0, o - DISPATCH_PAGE_SIZE))
            }
            data-testid="history-prev"
          >
            {tString("dispatch.history.prev")}
          </Button>
          <Button
            size="sm"
            variant="flat"
            isDisabled={!hasMore || loading}
            onPress={() => setOffset((o) => o + DISPATCH_PAGE_SIZE)}
            data-testid="history-next"
          >
            {tString("dispatch.history.next")}
          </Button>
        </div>
      </div>

      <OrderDetailDrawer
        businessId={businessId}
        orderId={detailId}
        isOpen={detailId != null}
        onClose={() => setDetailId(null)}
        // History rows are finished deliveries: there is no driver to assign.
        drivers={[]}
        onAdvance={async (id, next) => {
          await deliveryApi.updateDeliveryOrderStatus(businessId, id, next);
          showSuccess(tString("dispatch.toasts.statusUpdated"));
          void load();
        }}
        onAssignDriver={async (id, driverId) => {
          await deliveryApi.assignDriver(businessId, id, driverId);
          showSuccess(tString("dispatch.toasts.driverAssigned"));
          void load();
        }}
        onCancel={async (order) => {
          try {
            await withManagerPin((pin) =>
              deliveryApi.cancelDeliveryOrder(
                businessId,
                order.id,
                "Cancelled from history",
                pin,
              ),
            );
            showSuccess(tString("dispatch.toasts.cancelled"));
            setDetailId(null);
            void load();
          } catch (err) {
            if (isPinEntryCancelled(err)) return;
            showError(tString("dispatch.toasts.cancelError"));
          }
        }}
        tString={tString}
        currency={currency}
        locale={locale}
        businessTimezone={timezone}
      />
    </section>
  );
}
