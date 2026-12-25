import type { BillItem } from "@/api/bills";
import type { Order } from "@/api/orders";

/** Ids of the orders that still wait for approval. */
export const waitingOrderIdsOf = (orders: Order[] = []): number[] =>
  orders
    .filter((order) => order.status === "pending")
    .map((order) => order.id);

/** Of these orders, how many have no dish on the bill yet. */
const countUnbilledOrders = (
  orderIds: number[],
  items: BillItem[] = [],
): number => {
  const billed = new Set(items.map((item) => Number(item.order_id ?? item.orderId)));
  return orderIds.filter((id) => !billed.has(id)).length;
};

/** Both counts for the payment form: not on the bill yet, and already charged. */
export const waitingOrderCounts = (
  orderIds: number[],
  items: BillItem[] = [],
): { waitingOrders: number; chargedWaitingOrders: number } => {
  const waitingOrders = countUnbilledOrders(orderIds, items);
  return {
    waitingOrders,
    chargedWaitingOrders: orderIds.length - waitingOrders,
  };
};
