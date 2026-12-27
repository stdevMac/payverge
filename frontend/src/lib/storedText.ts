import { getTranslation } from "@/i18n/getTranslation";
import type { Locale } from "@/i18n/localeRegistry";

/**
 * Sentences the server stores in English with a cash movement, a stock
 * movement, a delivery step, a bill, a print job or an invoice. The groups are
 * the parts that stay.
 */
const KNOWN: [RegExp, string][] = [
  [/^cash payment$/, "cashPayment"],
  [/^cash refund$/, "cashRefund"],
  [/^Initial stock level$/, "initialStock"],
  [/^Stock level updated from inventory item editor$/, "stockEdited"],
  [/^Consumed by approved order (.+)$/, "stockUsed"],
  [/^Restored by voided order line (.+)$/, "stockBackVoided"],
  [/^Restored by cancelled order (.+)$/, "stockBackCancelled"],
  [/^Reservation bill for (.+) \((\d+) guests\)$/, "reservationBill"],
  [/^Guest delivery checkout created$/, "deliveryOrdered"],
  [/^Accepted — awaiting guest payment$/, "deliveryAwaitsPayment"],
  [/^Accepted — cash on delivery, kitchen started$/, "deliveryCash"],
  [/^Accepted — nothing to pay, kitchen started$/, "deliveryNothingToPay"],
  [/^Payment received — kitchen started$/, "deliveryPaid"],
  [/^Driver (.+) assigned$/, "driverAssigned"],
  [/^Driver changed from (.+) to (.+)$/, "driverChanged"],
  [/^operator edit: /, "deliveryEdited"],
  [/^Order cancelled: cancelled via status update$/, "deliveryCancelled"],
  [/^Order expired: payment window expired$/, "deliveryExpired"],
  [/^Order failed: delivery failed$/, "deliveryFailed"],
  [/^Order rejected: (.+)$/, "deliveryRejectedFor"],
  [/^(?:Order cancelled: )?bill_closed$/, "billClosed"],
  [/^Order cancelled: (.+)$/, "deliveryCancelledFor"],
  [/^Cleared from Live View$/, "billCleared"],
  [/^Merged from Live View$/, "billMerged"],
  [/^Transferred from Live View(?: \(merge\))?$/, "billMoved"],
  [/^(?:unpaid check abandoned|stale open bill abandoned by lifecycle sweeper)$/, "billLeftUnpaid"],
  [/^Rounded to whole (.+)$/, "roundedWhole"],
  [/^Delivery called off$/, "deliveryCalledOff"],
  [/^(?:reclaimed: worker presumed crashed mid-print|reclaimed: browser lease expired)$/, "printInterrupted"],
  [/^browser agent retry requested$/, "printAgain"],
  [/^browser agent failed job$/, "printFailed"],
  [/^the printer was disabled$/, "printerDisabled"],
  [/^no printer registered for role$/, "noPrinter"],
  [/^the ticket never reached a printer$/, "printNeverSent"],
  [/^the order was ready before the ticket could print$/, "printTooLate"],
  [/^abandoned: no browser print station claimed this job$/, "printNoDevice"],
  [/^the bill was refunded in full, so there is nothing to invoice$/, "invoiceNothing"],
  [/^the invoice was issued in the test system before the invoice setup changed, so it needs no credit note$/, "invoiceTest"],
  [/^invoice (.+) was authorized before the bill was refunded in full; reconcile manually and credit it$/, "invoiceToCredit"],
  [/^the bill was refunded in full, but the tax authority did not confirm what became of invoice (.+); reconcile manually$/, "invoiceUnconfirmed"],
  [/^voucher (.+) may have been authorized for tax id (.+) in production before the invoice setup changed; look it up there, or put the earlier setup back and retry$/, "invoiceOldSetup"],
  [/^the invoice was issued by tax id (.+) in production, which is not the current invoice setup; issue the credit note by hand, or put the earlier setup back and retry$/, "creditOldSetup"],
];

/** The ready-made refund reasons. They are saved in the language of the refund. */
const REFUND_REASONS = ["soldOut", "changedMind", "mistake"].map(
  (reason) => `billManager.voidRefund.refundModal.reasons.${reason}`,
);
const REFUND_REASON_KEYS = new Map(
  REFUND_REASONS.flatMap((key) =>
    (["en", "es", "es-AR"] as const).map(
      (saved) => [String(getTranslation(key, saved)), key] as const,
    ),
  ),
);

/** A text from the server for the reader. What a person typed stays as it is. */
export function storedText(text: string, locale: string): string {
  for (const [pattern, key] of KNOWN) {
    const match = pattern.exec(text);
    if (match) {
      return getTranslation(`common.storedText.${key}`, locale as Locale, {
        a: match[1] ?? "",
        b: match[2] ?? "",
      }) as string;
    }
  }
  const refundReason = REFUND_REASON_KEYS.get(text);
  return refundReason
    ? String(getTranslation(refundReason, locale as Locale))
    : text;
}
