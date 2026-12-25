"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  getGuestOrdersByBillNumber,
  parseOrderItems,
  type Order,
} from "@/api/orders";
import { usePolling } from "@/hooks/usePolling";
import {
  lastGuestBillToken,
  readHandledOrders,
  rememberGuestBill,
  storeHandledOrders,
} from "@/lib/guestLastBill";

const UNFINISHED = new Set(["pending", "approved", "in_kitchen"]);
/** Set by the server on orders that ended because their bill was closed. */
const BILL_CLOSED_REASON = "bill_closed";
const HOUR_MS = 60 * 60 * 1000;

export interface GuestOrderDish {
  menuItemId: string;
  name: string;
  quantity: number;
}

export interface GuestOrderRow {
  id: number;
  status: Order["status"];
  /** Set when the restaurant ended the order. */
  rejected: null | "not_accepted" | "cancelled";
  reason: string;
  dishes: GuestOrderDish[];
}

function age(timestamp: string | null | undefined, now: number): number {
  const at = timestamp ? Date.parse(timestamp) : Number.NaN;
  return Number.isFinite(at) ? now - at : 0;
}

/** An order the restaurant turned down or took back, not one a guest cancelled. */
export function isRejectedByRestaurant(order: Order): boolean {
  return (
    order.status === "cancelled" &&
    !order.cancelled_by_guest &&
    order.cancel_reason !== BILL_CLOSED_REASON
  );
}

/** Who ended a cancelled order, in words that are true for the guest. */
export function cancelledOrderLabelKey(order: Order): string {
  if (!isRejectedByRestaurant(order)) return "orders.cancelled";
  return order.approved_at ? "orders.cancelledByRestaurant" : "orders.notAccepted";
}

/** An order that only ended with its bill is no news about the order. */
export function endedWithBill(order: Order): boolean {
  return order.status === "cancelled" && order.cancel_reason === BILL_CLOSED_REASON;
}

/**
 * The orders worth a line on the guest's screen: news about a refused one
 * first, then the running ones, newest first. An order is left out once it was
 * put away, and old ones never greet a phone that just joined the table.
 */
export function guestOrderRows(
  orders: readonly Order[],
  handled: ReadonlySet<string>,
  now: number,
): GuestOrderRow[] {
  const rows: GuestOrderRow[] = [];
  for (const order of orders) {
    if (handled.has(`${order.id}:${order.status}`)) continue;
    const rejected = isRejectedByRestaurant(order);
    if (rejected) {
      if (age(order.cancelled_at ?? order.updated_at, now) > HOUR_MS) continue;
    } else {
      if (!UNFINISHED.has(order.status) && order.status !== "ready") continue;
      if (age(order.updated_at, now) > 3 * HOUR_MS) continue;
    }
    rows.push({
      id: order.id,
      status: order.status,
      rejected: !rejected
        ? null
        : order.approved_at
          ? "cancelled"
          : "not_accepted",
      reason: rejected ? (order.cancel_reason ?? "").trim() : "",
      dishes: parseOrderItems(order.items)
        .filter(
          ({ item_type }) => item_type !== "bundle_item" && item_type !== "discount",
        )
        .map((item) => ({
          menuItemId: item.menu_item_id || "",
          name: item.menu_item_name,
          quantity: item.quantity,
        })),
    });
  }
  return rows.sort(
    (a, b) =>
      Number(Boolean(b.rejected)) - Number(Boolean(a.rejected)) || b.id - a.id,
  );
}

/**
 * Follows the orders of one bill for the menu and table pages. `revision` goes
 * up whenever something happened (an order was sent, the table's live stream
 * spoke). Accepting or cooking also arrives there; polling covers the phones
 * whose stream is down.
 */
export function useGuestOrderStatus({
  billToken,
  revision,
  streamConnected,
}: {
  billToken: string | null;
  revision: number;
  streamConnected: boolean;
}) {
  const [orders, setOrders] = useState<{ token: string; list: Order[] } | null>(
    null,
  );
  const [handled, setHandled] = useState<string[]>([]);
  const tokenRef = useRef(billToken);
  tokenRef.current = billToken;
  const generationRef = useRef(0);

  useEffect(() => {
    setHandled(billToken ? readHandledOrders(billToken) : []);
  }, [billToken]);

  const refresh = useCallback(async () => {
    if (!billToken) return;
    const generation = ++generationRef.current;
    const response = await getGuestOrdersByBillNumber(billToken, {
      disableCache: true,
    });
    // An older answer must not turn "Accepted" back into "Sent".
    if (generation !== generationRef.current || tokenRef.current !== billToken) {
      return;
    }
    setOrders({ token: billToken, list: response?.orders ?? [] });
  }, [billToken]);

  useEffect(() => {
    // A failed read keeps what is on screen; the next one corrects it.
    refresh().catch(() => undefined);
  }, [refresh, revision]);

  /** Show an order the server just confirmed without waiting for a read. */
  const showSent = useCallback((token: string, order: Order | undefined) => {
    if (!order?.id) return;
    generationRef.current += 1;
    setOrders((current) => ({
      token,
      list: [
        order,
        ...(current?.token === token
          ? current.list.filter(({ id }) => id !== order.id)
          : []),
      ],
    }));
  }, []);

  const list = useMemo(
    () => (orders && orders.token === billToken ? orders.list : []),
    [orders, billToken],
  );
  const unfinished = list.some((order) => UNFINISHED.has(order.status));
  usePolling({
    callback: refresh,
    interval: !unfinished ? 60_000 : streamConnected ? 30_000 : 15_000,
    enabled: Boolean(billToken) && (unfinished || !streamConnected),
    immediate: false,
  });

  const rows = useMemo(
    () => guestOrderRows(list, new Set(handled), Date.now()),
    [list, handled],
  );

  const dismiss = useCallback(
    (row: GuestOrderRow) => {
      if (!billToken) return;
      // What this page knows counts too: with storage blocked nothing is read
      // back, and a line put away earlier would return.
      const next = [
        ...new Set([
          ...readHandledOrders(billToken),
          ...handled,
          `${row.id}:${row.status}`,
        ]),
      ];
      storeHandledOrders(billToken, next);
      setHandled(next);
    },
    [billToken, handled],
  );

  return { rows, dismiss, refresh, showSent };
}

/**
 * The bill this phone follows at a table: the open one, or for a few hours the
 * last one it saw there, so a refusal or a receipt is not lost with the bill.
 */
export function useFollowedGuestBill(
  tableCode: string,
  openBillToken: string | null | undefined,
  ready: boolean,
): string | null {
  const openToken = openBillToken?.trim() || null;
  const [lastToken, setLastToken] = useState<string | null>(null);
  const wasOpenRef = useRef<{ tableCode: string; token: string } | null>(null);
  useEffect(() => {
    if (!ready) return;
    if (openToken) {
      wasOpenRef.current = { tableCode, token: openToken };
      rememberGuestBill(tableCode, openToken);
      setLastToken(openToken);
      return;
    }
    const wasOpen = wasOpenRef.current;
    wasOpenRef.current = null;
    // The hours count from when the bill ended, not from when it was opened.
    if (wasOpen?.tableCode === tableCode) {
      rememberGuestBill(tableCode, wasOpen.token);
    }
    setLastToken(lastGuestBillToken(tableCode));
  }, [openToken, ready, tableCode]);
  return openToken ?? (ready ? lastToken : null);
}

/**
 * Why a bill ended without being paid, in the words the guest should read. Only
 * a cancelled order is called one: staff also void a table nobody ordered at.
 */
export async function voidedBillReason(
  billToken: string,
): Promise<"rejected" | "cancelled_by_guest" | "closed"> {
  try {
    const { orders } = await getGuestOrdersByBillNumber(billToken, {
      disableCache: true,
    });
    const cancelled = (orders ?? []).filter(
      ({ status }) => status === "cancelled",
    );
    if (cancelled.some(({ cancel_reason }) => cancel_reason === BILL_CLOSED_REASON)) {
      return "closed";
    }
    const last = cancelled.sort(
      (a, b) =>
        Date.parse(b.cancelled_at ?? b.updated_at) -
        Date.parse(a.cancelled_at ?? a.updated_at),
    )[0];
    if (!last) return "closed";
    return isRejectedByRestaurant(last) ? "rejected" : "cancelled_by_guest";
  } catch {
    return "closed";
  }
}
