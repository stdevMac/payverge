import type { Order } from "@/api/orders";
import {
  getBillLocationLabel,
  type BillLocationFields,
  type BillLocationLabels,
} from "@/lib/tableLabel";

/**
 * Visible text separator between kitchen / KDS order number and bill label.
 * CSS gap, wrap, or stacked buttons are not text nodes — live QA reads
 * innerText and treats `#G86-36604192Cuenta n.º 1132` as smashed (#775).
 */
export const KITCHEN_TICKET_IDENTITY_SEP = " · ";

export function kitchenTicketIdentityText(
  orderNumber: string,
  billLabel: string,
): string {
  return `#${orderNumber}${KITCHEN_TICKET_IDENTITY_SEP}${billLabel}`;
}

/**
 * Where the food goes: "Table 1", the counter, or delivery. Null when the order
 * does not say: a live event can arrive without its bill or the table's name,
 * and then the card keeps the order number instead of a wrong place.
 */
export function orderLocationLabel(
  order: Pick<Order, "bill" | "delivery">,
  labels: BillLocationLabels,
): string | null {
  if (order.delivery) return labels.delivery;
  const bill = order.bill as (BillLocationFields & { id?: number }) | undefined;
  if (!bill) return null;
  const known =
    bill.table?.name ||
    bill.table_name ||
    (!bill.table_id && (bill.counter_id || bill.id));
  return known ? getBillLocationLabel(bill, labels) : null;
}
