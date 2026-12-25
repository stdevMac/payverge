"use client";

import { useState } from "react";
import type { Order } from "@/api/orders";
import { getBill } from "@/api/bills";
import { useReductionLimit } from "@/hooks/useReductionLimit";

/**
 * Whether this person has to ask a manager to cancel an order, so that nobody
 * fills in a reason first. Mirrors CheckOrderCancelTx in the backend, which has
 * the last word.
 *
 * On a bill with a payment, a waiting order may still go when the bill does not
 * charge it yet. Only the bill's lines tell, so they are read when somebody
 * presses the button.
 */
export function useOrderCancelGate() {
  const limit = useReductionLimit();
  const [charged, setCharged] = useState<ReadonlySet<number>>(new Set());

  const needsManager = (
    order: Order,
    paid: number = order.bill?.paid_amount ?? 0,
  ): boolean => {
    if (limit === "none") return false;
    if (order.status !== "pending") return limit !== "kitchen" || paid > 0;
    return paid > 0 && charged.has(order.id);
  };

  /** Resolves to false when a manager has to do it. */
  const mayCancel = async (
    order: Order,
    paid: number = order.bill?.paid_amount ?? 0,
  ): Promise<boolean> => {
    if (needsManager(order, paid)) return false;
    if (limit === "none" || order.status !== "pending" || !(paid > 0))
      return true;
    try {
      const { bill, items } = await getBill(order.bill_id, undefined, 1);
      if (!(bill.paid_amount > 0)) return true;
      const isCharged = items.some((item) => {
        const orderId = item.order_id ?? item.orderId;
        return !orderId || Number(orderId) === order.id;
      });
      if (isCharged) setCharged((prev) => new Set(prev).add(order.id));
      return !isCharged;
    } catch {
      return true; // the backend decides
    }
  };

  return { needsManager, mayCancel };
}
