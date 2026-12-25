"use client";

import React, { useRef, useState } from "react";
import { Button } from "@nextui-org/react";
import { ChefHat } from "lucide-react";
import toast from "react-hot-toast";
import type { BillItem } from "@/api/bills";
import { createOrder } from "@/api/orders";
import {
  countBillPortions,
  getBillItemType,
  isOperatorFoodBillLine,
} from "@/lib/billBundleGrouping";
import { noteOwnAction } from "@/lib/ownActions";
import { randomUUID } from "@/lib/randomUUID";
import { getApiErrorCode, getApiErrorStatus } from "@/utils/apiError";
import { btnSecondaryNextUI } from "../ui/buttonStyles";

/** The dishes of a bill that no kitchen order has. */
export function unsentDishes(items: BillItem[]): BillItem[] {
  return items.filter(
    (item) => isOperatorFoodBillLine(item) && !(item.order_id ?? item.orderId),
  );
}

/**
 * Dishes that are charged but were never ordered: the order of a new bill got
 * lost, or staff put them on the bill by hand. Only staff know which, so they
 * are asked. Sending links the lines to the order and charges nothing again.
 */
export function UnsentDishes({
  businessId,
  billId,
  items,
  tString,
  onSent,
}: {
  businessId: number;
  billId: number;
  items: BillItem[];
  tString: (key: string) => string;
  onSent: () => void;
}) {
  const [isSending, setIsSending] = useState(false);
  const isSendingRef = useRef(false);
  const dishes = unsentDishes(items);
  if (dishes.length === 0) return null;
  const count = countBillPortions(dishes);

  const send = async () => {
    if (isSendingRef.current) return;
    isSendingRef.current = true;
    setIsSending(true);
    noteOwnAction("bill", billId);
    try {
      await createOrder(
        businessId,
        {
          bill_id: billId,
          items_on_bill: true,
          items: dishes.map((item) => ({
            menu_item_name: item.name,
            menu_item_id: item.menu_item_id,
            quantity: item.quantity,
            price: item.price,
            item_type: getBillItemType(item) as "menu_item" | "bundle",
            bundle_id: item.bundle_id ?? item.bundleId,
            source_offer_id: item.source_offer_id ?? item.sourceOfferId,
            options: item.options,
          })),
        },
        // A line can only be on one order, so a repeat never sends it twice.
        { idempotencyKey: randomUUID() },
      );
      toast.success(tString("unsentDishes.sent"));
    } catch (error) {
      const status = getApiErrorStatus(error) ?? 0;
      toast.error(
        tString(
          getApiErrorCode(error) === "order_items_not_on_bill"
            ? "unsentDishes.changed"
            : status >= 400 && status < 500
              ? "unsentDishes.refused"
              : "unsentDishes.unclear",
        ),
      );
    } finally {
      isSendingRef.current = false;
      setIsSending(false);
      onSent();
    }
  };

  return (
    <div
      className="space-y-3 rounded-2xl border border-amber-200 bg-amber-50 p-4"
      data-testid="bill-unsent-dishes"
    >
      <div>
        <p className="text-sm font-semibold text-ink-950">
          {tString(
            count === 1 ? "unsentDishes.titleOne" : "unsentDishes.title",
          ).replace("{count}", String(count))}
        </p>
        <p className="mt-1 text-sm text-ink-600">
          {tString("unsentDishes.hint")}
        </p>
      </div>
      <Button
        radius="full"
        className={`min-h-11 w-full ${btnSecondaryNextUI}`}
        startContent={<ChefHat className="h-4 w-4" aria-hidden="true" />}
        isLoading={isSending}
        isDisabled={isSending}
        onPress={send}
      >
        {tString("unsentDishes.send")}
      </Button>
    </div>
  );
}
