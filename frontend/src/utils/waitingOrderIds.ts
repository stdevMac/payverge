import type { Order } from "@/api/orders";

/** Ids of the orders that still wait for approval. */
export const waitingOrderIdsOf = (orders: Order[] = []): number[] =>
  orders
    .filter((order) => order.status === "pending")
    .map((order) => order.id);
