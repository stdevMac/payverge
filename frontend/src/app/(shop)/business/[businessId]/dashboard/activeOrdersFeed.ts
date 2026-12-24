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
 * The board after a bill was paid or closed. Food that is still being made
 * stays, as in the backend feed: guests often pay before it is served.
 */
export function dropSettledBillOrders(
  orders: Record<number, Order[]>,
  billId: number,
): Record<number, Order[]> {
  if (!orders[billId]) return orders;
  const { [billId]: settled, ...rest } = orders;
  const cooking = settled.filter((order) =>
    ["approved", "in_kitchen", "ready"].includes(order.status),
  );
  return cooking.length ? { ...rest, [billId]: cooking } : rest;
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
