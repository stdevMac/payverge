import type { Dollars } from "@/types/money";
import {
  getAllActiveOrders,
  keepOrdersOfFailedStatuses,
  type ActiveOrdersResult,
  type Order,
} from "@/api/orders";

const LIVE_STATUSES: Order["status"][] = [
  "pending",
  "approved",
  "in_kitchen",
  "ready",
];
const TERMINAL_STATUSES: Order["status"][] = ["cancelled", "delivered"];

export interface ActiveOrdersFeed {
  items: Order[];
  /** A row limit was reached; a failed request does not count as one. */
  capped: boolean;
  /** Same, for live orders only: a ticket may be missing from the kitchen. */
  liveCapped: boolean;
  warning?: string;
  failure?: ActiveOrdersResult["failure"];
  /** True when every live status was loaded. */
  liveLoaded: boolean;
}

/**
 * Loads the orders behind the Kitchen and Bills tabs. The live queue and the
 * terminal history are separate requests, so history cannot eat the row budget
 * and hide a pending approval, and one failing does not discard the other.
 * Never rejects: `failure` names the statuses that could not be loaded.
 */
export async function fetchActiveOrdersFeed(
  businessId: number,
): Promise<ActiveOrdersFeed> {
  const load = async (
    statuses: Order["status"][],
    options: { maxRows?: number; sort: "asc" | "desc" },
  ): Promise<Omit<ActiveOrdersResult, "metadata">> => {
    try {
      return await getAllActiveOrders(businessId, {
        statuses,
        activeBillsOnly: true,
        ...options,
      });
    } catch (error) {
      return { items: [], capped: false, failure: { statuses, error } };
    }
  };

  const [live, terminal] = await Promise.all([
    // Kitchen is a FIFO board: oldest first, so a row cap drops the newest
    // orders, never the ones a cook works next.
    load(LIVE_STATUSES, { sort: "asc" }),
    load(TERMINAL_STATUSES, { maxRows: 50, sort: "desc" }),
  ]);
  const failures = [live.failure, terminal.failure].filter(
    (failure) => failure !== undefined,
  );

  return {
    items: [...live.items, ...terminal.items],
    capped: [live, terminal].some((leg) => leg.capped && !leg.failure),
    liveCapped: live.capped && !live.failure,
    warning: live.warning || terminal.warning,
    failure: failures.length
      ? {
          statuses: failures.flatMap((failure) => failure.statuses),
          error: failures[0].error,
        }
      : undefined,
    liveLoaded: !live.failure,
  };
}

/**
 * A bill of a live event names its table only by database id. This adds the
 * name the dashboard already knows, so nobody has to approve a bare number.
 */
export function withTableName<
  T extends {
    table_id?: number;
    table_name?: string;
    table?: { name?: string | null } | null;
  },
>(bill: T, names: ReadonlyMap<number, string>): T {
  const name = bill.table_id ? names.get(bill.table_id) : undefined;
  return name && !bill.table?.name && !bill.table_name
    ? { ...bill, table_name: name }
    : bill;
}

/**
 * The board after an `order.updated` event. An older backend sends the bill
 * without its table, which would show the table's database id, or without the
 * counter's name: keep the known place while the bill is still there.
 */
export function applyOrderUpdate(
  orders: Record<number, Order[]>,
  order: Order,
): Record<number, Order[]> {
  const existing = orders[order.bill_id] || [];
  const known = existing.find((o) => o.id === order.id);
  if (!known) return { ...orders, [order.bill_id]: [...existing, order] };

  const { bill } = order;
  const table = known.bill?.table;
  const counterName = known.bill?.counter_name;
  let next = order;
  if (bill && !bill.table && table && bill.table_id === known.bill?.table_id) {
    next = { ...order, bill: { ...bill, table } };
  } else if (
    bill &&
    counterName &&
    !bill.counter_name &&
    bill.counter_id === known.bill?.counter_id
  ) {
    next = { ...order, bill: { ...bill, counter_name: counterName } };
  }
  return {
    ...orders,
    [order.bill_id]: existing.map((o) => (o.id === order.id ? next : o)),
  };
}

/**
 * Takes back a status change that was shown before the server refused it or
 * could not be reached. A newer copy of the order that arrived meanwhile stays.
 */
export function restoreOrder(
  orders: Record<number, Order[]>,
  previous: Order,
  shownAt: string,
): Record<number, Order[]> {
  const list = orders[previous.bill_id];
  if (!list?.some((o) => o.id === previous.id && o.updated_at === shownAt))
    return orders;
  return {
    ...orders,
    [previous.bill_id]: list.map((o) => (o.id === previous.id ? previous : o)),
  };
}

/** The board after a bill's paid amount changed: its orders carry the bill. */
export function applyBillPaid(
  orders: Record<number, Order[]>,
  billId: number,
  paid: Dollars,
): Record<number, Order[]> {
  const list = orders[billId];
  if (!list?.some((o) => o.bill && o.bill.paid_amount !== paid)) return orders;
  return {
    ...orders,
    [billId]: list.map((o) =>
      o.bill ? { ...o, bill: { ...o.bill, paid_amount: paid } } : o,
    ),
  };
}

/**
 * The board after a bill was paid or closed. Food that is still being made
 * stays, as in the backend feed: guests often pay before it is served. On a paid
 * bill, so does an order that still waits for approval: nobody has cooked it.
 */
export function dropSettledBillOrders(
  orders: Record<number, Order[]>,
  billId: number,
  paid = false,
): Record<number, Order[]> {
  if (!orders[billId]) return orders;
  const { [billId]: settled, ...rest } = orders;
  const unfinished = settled.filter(
    (order) =>
      ["approved", "in_kitchen", "ready"].includes(order.status) ||
      (paid && order.status === "pending"),
  );
  return unfinished.length ? { ...rest, [billId]: unfinished } : rest;
}

/** Orders by bill id; orders of failed statuses stay as last known. */
export function mergeActiveOrders(
  previous: Record<number, Order[]>,
  feed: Pick<ActiveOrdersFeed, "items" | "failure">,
): Record<number, Order[]> {
  const byBill: Record<number, Order[]> = {};
  const orders = keepOrdersOfFailedStatuses(
    Object.values(previous).flat(),
    feed,
  );
  for (const order of orders) {
    (byBill[order.bill_id] ??= []).push(order);
  }
  return byBill;
}
