import type { BillHistoryEvent } from "@/api/bills";
import en from "@/i18n/messages/en/billManager.json";
import es from "@/i18n/messages/es/billManager.json";
import { moneyHistoryCopy } from "./billMoneyHistory";

const translator = (messages: unknown) => (key: string) =>
  key
    .split(".")
    .reduce<unknown>(
      (node, part) => (node as Record<string, unknown>)?.[part],
      messages,
    ) as string;

const copy = (event: Partial<BillHistoryEvent>, messages: unknown = en) =>
  moneyHistoryCopy(
    event as BillHistoryEvent,
    translator(messages),
    (amount) => `$${amount.toFixed(2)}`,
  );

describe("moneyHistoryCopy", () => {
  it("shows the amount, method and reason of a refund", () => {
    const refund = {
      event_type: "payment.refunded",
      reason: "cold $& food",
      details: { amount: 25, tip_amount: 5, payment_method: "crypto" },
    };
    expect(copy(refund)).toEqual({
      title: "Payment refunded",
      body: "$30.00 refunded (Crypto). Reason: cold $& food",
    });
    expect(copy(refund, es).title).toBe("Pago reembolsado");
  });

  it("shows why a bill was voided", () => {
    expect(copy({ event_type: "bill.voided", reason: "duplicate" })).toEqual({
      title: "Bill voided",
      body: "Reason: duplicate",
    });
    expect(
      copy({
        event_type: "bill.voided",
        reason: "Cleared from Live View",
        details: { source: "live_view_clear" },
      }).body,
    ).toBe("The table was cleared in Live View.");
  });

  it("never shows a raw event code", () => {
    expect(copy({ event_type: "bill.abandoned", reason: "system" }).title).toBe(
      "Bill closed unpaid",
    );
    expect(copy({ event_type: "bill.something_new" }).title).toBe(
      "Bill activity",
    );
  });
});
