import { alertTabSpec } from "./alertNavigation";
import type { OperationalAlert } from "@/api/operationalAlerts";

const base = {
  id: 1,
  business_id: 1,
  status: "open",
  priority: "normal",
  title: "t",
  body: "b",
  claimed_by_name: null,
  last_event_at: "",
  created_at: "",
  updated_at: "",
} as const;

function alert(over: Partial<OperationalAlert>): OperationalAlert {
  return {
    ...base,
    alert_type: "order_new",
    resource_type: "order",
    resource_id: 5,
    ...over,
  } as OperationalAlert;
}

describe("alertTabSpec", () => {
  it("focuses the exact bill for bill-resource alerts", () => {
    expect(
      alertTabSpec(
        alert({
          alert_type: "bill_new",
          resource_type: "bill",
          resource_id: 42,
        }),
      ),
    ).toBe("bills?billId=42");
  });

  it("opens the printers tab for a ticket that did not print", () => {
    const stale = { alert_type: "print_queue_stale", resource_id: 9 } as const;
    expect(alertTabSpec(alert({ ...stale, resource_type: "print_job" }))).toBe(
      "printers",
    );
    // The paid-receipt alert shares the type but is about a bill.
    expect(alertTabSpec(alert({ ...stale, resource_type: "bill" }))).toBe(
      "bills?billId=9",
    );
  });

  it("never treats a webhook_event resource id as a bill id", () => {
    expect(
      alertTabSpec(
        alert({
          alert_type: "payment_refund_review",
          resource_type: "webhook_event",
          resource_id: 901,
        }),
      ),
    ).toBe("bills");
  });

  it("opens the bill of a payment that is only at the provider", () => {
    expect(
      alertTabSpec(
        alert({
          alert_type: "payment_refund_review",
          resource_type: "provider_payment",
          resource_id: 4503599627370497,
          metadata: { bill_id: 57 },
        }),
      ),
    ).toBe("bills?billId=57");
  });

  // F-cand-11: record-specific deep links when resource_id is present
  it("deep-links reservation alerts to reservationId", () => {
    expect(
      alertTabSpec(
        alert({
          alert_type: "reservation_new",
          resource_type: "reservation",
          resource_id: 77,
        }),
      ),
    ).toBe("reservations?reservationId=77");
  });

  it("deep-links service_call to tables?tableId=", () => {
    expect(
      alertTabSpec(
        alert({
          alert_type: "service_call",
          resource_type: "table",
          resource_id: 12,
        }),
      ),
    ).toBe("tables?tableId=12");
  });

  it("deep-links delivery_new to delivery dispatch sub-tab", () => {
    expect(
      alertTabSpec(alert({ alert_type: "delivery_new", resource_id: 9 })),
    ).toBe("delivery?sub=dispatch");
  });

  it("deep-links order/payment alerts with resource_id to billId when typed as bill", () => {
    expect(
      alertTabSpec(
        alert({
          alert_type: "payment_received",
          resource_type: "bill",
          resource_id: 42,
        }),
      ),
    ).toBe("bills?billId=42");
  });

  it.each([
    ["order_new", "order"],
    ["payment_requested", "alternative_payment"],
    ["payment_received", "alternative_payment"],
    ["payment_received", "payment"],
    ["payment_refund_review", "payment_refund"],
  ] as const)("opens the bill named by a %s alert on a %s", (type, resource) => {
    const at = (metadata: Record<string, unknown>) =>
      alertTabSpec(
        alert({
          alert_type: type,
          resource_type: resource,
          resource_id: 812,
          metadata,
        }),
      );
    expect(at({ bill_id: 640 })).toBe("bills?billId=640");
    expect(at({ bill_id: "640" })).toBe("bills?billId=640");
    expect(at({})).toBe("bills");
    expect(at({ bill_id: "x" })).toBe("bills");
    expect(at({ bill_id: 0 })).toBe("bills");
  });

  it.each([
    ["order_new", "bills"],
    ["kitchen_order_ready", "kitchen"],
    ["reservation_new", "reservations?reservationId=5"],
    ["reservation_approval", "reservations?reservationId=5"],
    ["delivery_new", "delivery?sub=dispatch"],
    ["payment_received", "bills"],
    ["payment_refund_review", "bills"],
    ["service_call", "tables?tableId=5"],
    ["ai_takeover", "ai-waiter"],
  ] as const)("%s → %s (with default resource_id)", (type, tab) => {
    expect(alertTabSpec(alert({ alert_type: type }))).toBe(tab);
  });

  it("falls back to bare rail when resource_id is missing", () => {
    expect(
      alertTabSpec(
        alert({ alert_type: "reservation_new", resource_id: null as never }),
      ),
    ).toBe("reservations");
    expect(
      alertTabSpec(
        alert({ alert_type: "service_call", resource_id: null as never }),
      ),
    ).toBe("tables");
  });

  it("returns null for unknown types", () => {
    expect(
      alertTabSpec(alert({ alert_type: "future_type" as never })),
    ).toBeNull();
  });
});
