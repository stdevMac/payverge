import type { OperationalAlert } from "@/api/operationalAlerts";
import { localizeAlert } from "./operationalAlertCopy";

function alert(
  alertType: OperationalAlert["alert_type"],
  overrides: Partial<OperationalAlert> = {},
): OperationalAlert {
  return {
    id: 1,
    business_id: 42,
    alert_type: alertType,
    resource_type: "bill",
    resource_id: 9,
    status: "open",
    priority: "high",
    title: "backend fallback",
    body: "backend fallback body",
    claimed_by_name: null,
    last_event_at: "2026-08-01T10:00:00Z",
    created_at: "2026-08-01T10:00:00Z",
    updated_at: "2026-08-01T10:00:00Z",
    metadata: { bill_number: "B-9" },
    ...overrides,
  };
}

describe("C10 operational alert wording contracts", () => {
  it("never calls a pending payment request received", () => {
    expect(localizeAlert(alert("payment_requested"), "en")).toEqual({
      title: "Payment requested",
      body: "Payment requested for bill #B-9",
    });
    expect(localizeAlert(alert("payment_received"), "en")).toEqual({
      title: "Payment received",
      body: "Payment received for bill #B-9",
    });
    expect(
      localizeAlert(
        alert("payment_received", {
          title: "Demo payment received",
          body: "B75-aff0f207-af2 was paid.",
          metadata: { demo: true },
        }),
        "en",
      ),
    ).toEqual({
      title: "Payment received",
      body: "B75-aff0f207-af2 was paid.",
    });
  });

  it.each(["cancelled", "rejected", "expired", "failed"])(
    "says that a paid delivery was called off (%s), not that money was refunded",
    (reason) => {
      const review = alert("payment_refund_review", {
        resource_type: "delivery",
        metadata: {
          delivery_id: 5,
          delivery_number: "DEL-5",
          bill_id: 9,
          bill_number: "B-9",
          reason,
        },
      });
      const failed = reason === "failed";
      expect(localizeAlert(review, "en")).toEqual({
        title: "Paid delivery called off: review the refund",
        body: `Delivery #DEL-5 ${failed ? "failed" : "was cancelled"}, but the guest has paid on bill #B-9. Nothing is refunded automatically. Check whether the guest should get money back.`,
      });
      for (const locale of ["es", "es-AR"] as const) {
        expect(localizeAlert(review, locale)).toEqual({
          title: "Envío pagado sin entregar: hay que revisar el reembolso",
          body: `El envío #DEL-5 ${failed ? "falló" : "se canceló"}, pero el cliente ya pagó en la cuenta #B-9. Nada se reembolsa automáticamente. Hay que revisar si corresponde devolverle dinero.`,
        });
      }
    },
  );

  it("surfaces an exhausted scheduled-report delivery as a failure needing review", () => {
    const copy = localizeAlert(
      alert("report_delivery_failed", {
        resource_type: "report_delivery",
        metadata: { schedule_id: 7 },
      }),
      "en",
    );
    expect(copy.title).toBe("Scheduled report delivery failed");
    expect(copy.body).toMatch(/needs review/i);
  });
});
