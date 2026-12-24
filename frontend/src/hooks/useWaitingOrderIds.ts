"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { getAllActiveOrders } from "@/api/orders";
import type { BillWithItemsResponse } from "@/api/bills";
import { useSSEEvents } from "@/hooks/useSSEEvents";
import { waitingOrderIdsOf } from "@/utils/waitingOrderIds";

const NO_ORDERS: number[] = [];

/**
 * Orders of a bill that still wait for approval, for screens that do not have
 * the live orders at hand. Empty until known and after a failed load: treating
 * an approved order as waiting would bill units the kitchen never makes.
 */
export function useWaitingOrderIds(
  businessId: number,
  bill: BillWithItemsResponse | null,
  enabled: boolean,
): number[] {
  const [ids, setIds] = useState<number[]>(NO_ORDERS);
  const requestRef = useRef(0);
  const billId = bill?.bill.id;
  const active =
    enabled &&
    Boolean(bill?.items?.some((item) => item.order_id ?? item.orderId));

  const load = useCallback(async () => {
    const request = ++requestRef.current;
    let next = NO_ORDERS;
    try {
      const { items } = await getAllActiveOrders(businessId, {
        statuses: ["pending"],
        activeBillsOnly: true,
      });
      next = waitingOrderIdsOf(items.filter((o) => o.bill_id === billId));
    } catch (error) {
      console.error("Error loading waiting orders:", error);
    }
    if (request === requestRef.current) setIds(next);
  }, [businessId, billId]);

  // `bill` is a new object after every edit, so the list follows the bill.
  useEffect(() => {
    if (active) void load();
    return () => {
      requestRef.current += 1;
    };
  }, [active, load, bill]);

  // Another bill, or a closed editor, starts from "none known".
  useEffect(() => () => setIds(NO_ORDERS), [active, billId]);

  useSSEEvents({
    businessId,
    enabled: active,
    onEvent: (event) => {
      if (event.type.startsWith("order.")) void load();
    },
    onReconnect: () => void load(),
  });

  return ids;
}
