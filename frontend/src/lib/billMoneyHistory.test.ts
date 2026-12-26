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

  it("shows how much was received and how, with the tip", () => {
    const payment = {
      event_type: "payment.recorded",
      details: { amount: 200, tip_amount: 20, payment_method: "cash" },
    };
    expect(copy(payment)).toEqual({
      title: "Payment received",
      body: "Cash $220.00 received.",
    });
    expect(copy(payment, es)).toEqual({
      title: "Pago recibido",
      body: "Efectivo: $220.00 recibidos.",
    });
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

  it("says how many loyalty points moved", () => {
    expect(
      copy({ event_type: "loyalty.points_returned", details: { points: 200 } }),
    ).toEqual({
      title: "Loyalty points returned",
      body: "Full refund: 200 points went back to the guest.",
    });
    expect(
      copy({ event_type: "loyalty.points_retaken", details: { points: 50 } })
        .body,
    ).toContain("50 points");
  });

  it("says where a bill opened again was before", () => {
    expect(
      copy({
        event_type: "bill.reopened",
        details: { former_place: "Patio 1" },
      }),
    ).toEqual({
      title: "Bill opened again",
      body: "A payment was removed. The bill was at Patio 1, which already has a new bill.",
    });
    expect(copy({ event_type: "bill.reopened" }).body).not.toContain("{place}");
  });

  it("says that staff paused USDC on a bill", () => {
    const { title, body } = copy({
      event_type: "bill.crypto_paused",
      details: { minutes: 45 },
    });
    expect(title).toBe("USDC paused");
    expect(body).toContain("for 45 minutes");
  });

  it("says who cannot pay in USDC after staff recorded a payment", () => {
    const paused = (extra: Record<string, unknown>) =>
      copy({
        event_type: "bill.crypto_paused",
        details: { minutes: 45, cause: "staff_payment", ...extra },
      }).body;
    expect(paused({ split_share_ids: [3] })).toContain("That guest cannot");
    expect(paused({})).toContain("on this bill for 45 minutes");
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
