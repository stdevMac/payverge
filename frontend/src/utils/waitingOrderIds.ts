import type { BillItem } from "@/api/bills";
import type { Order } from "@/api/orders";

/** Ids of the orders that still wait for approval. */
export const waitingOrderIdsOf = (orders: Order[] = []): number[] =>
  orders
    .filter((order) => order.status === "pending")
    .map((order) => order.id);

/** Of these orders, how many have no dish on the bill yet. */
export const countUnbilledOrders = (
  orderIds: number[],
  items: BillItem[] = [],
): number => {
  const billed = new Set(items.map((item) => Number(item.order_id ?? item.orderId)));
  return orderIds.filter((id) => !billed.has(id)).length;
};
