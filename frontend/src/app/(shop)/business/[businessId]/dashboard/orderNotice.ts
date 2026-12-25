import type { Order } from "@/api/orders";
import { isOwnAction } from "@/lib/ownActions";
import { toFulfillmentLines } from "@/utils/orderFulfillment";

export interface OrderNotice {
  kind: "ready" | "cancelled";
  /** The order as this screen last knew it: it carries the table's name. */
  order: Order;
  /** The dishes, as "2x Fries, 1x Soup". */
  dishes: string;
  reason?: string;
}

/**
 * What a live order event means for the people in this dashboard, or null.
 *
 * `before` is the order as this screen knew it. Whoever pressed the button
 * already has the new status on the screen, so nothing is announced to them;
 * an order this screen never saw is not announced either.
 */
export function orderNotice(
  before: Order | undefined,
  after: {
    status: string;
    cancelled_by?: string | null;
    reason?: string | null;
  },
): OrderNotice | null {
  if (!before || before.status === after.status) return null;
  const dishes = toFulfillmentLines(before.items)
    .map((line) => `${line.quantity}x ${line.menu_item_name}`)
    .join(", ");
  if (after.status === "ready") return { kind: "ready", order: before, dishes };
  if (after.status !== "cancelled") return null;
  // A guest takes back their own order before anybody accepted it.
  if (after.cancelled_by === "guest") return null;
  if (isOwnAction("cancel", before.id)) return null;
  return {
    kind: "cancelled",
    order: before,
    dishes,
    reason: after.reason?.trim() || undefined,
  };
}

/** Tables with food waiting at the pass, from the orders already loaded. */
export function readyTables(
  orders: Record<number, Order[] | undefined>,
): ReadonlySet<number> {
  const ids = new Set<number>();
  for (const order of Object.values(orders).flatMap((list) => list ?? [])) {
    if (order.status === "ready" && order.bill?.table_id) {
      ids.add(order.bill.table_id);
    }
  }
  return ids;
}
