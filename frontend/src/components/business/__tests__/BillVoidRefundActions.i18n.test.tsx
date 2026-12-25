/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";

jest.mock("@/api/bills", () => ({
  getBillAudit: jest.fn().mockResolvedValue({ entries: [] }),
  voidBill: jest.fn(),
  refundBillPayment: jest.fn(),
}));

jest.mock("@/api/currency", () => ({
  formatCurrency: (amount: number) => `$${(amount || 0).toFixed(2)}`,
}));

jest.mock("@/components/business/managerPin/ManagerPinProvider", () => ({
  useWithManagerPin: () => ({
    withManagerPin: (fn: (pin?: string) => Promise<unknown>) => fn(undefined),
  }),
}));

// Simulate a Spanish operator: getTranslation maps the void-button key.
const ES: Record<string, string> = {
  "billManager.voidRefund.actions.voidBill": "Anular factura",
  "billManager.voidRefund.actions.refundPayment": "Reembolsar pago",
};
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es" }),
  getTranslation: (key: string) => ES[key] ?? key,
}));

const mockStaff = { isStaff: false, permissions: [] as string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));

import { BillVoidRefundActions } from "../BillVoidRefundActions";
import { getBillAudit, refundBillPayment } from "@/api/bills";

function makeBill() {
  return {
    bill: {
      id: 99,
      bill_number: "B-1",
      status: "open",
      paid_amount: 0,
      payments: [],
    },
  } as unknown as Parameters<typeof BillVoidRefundActions>[0]["bill"];
}

it("renders the void action via the translation helper (es), not hardcoded English", async () => {
  render(
    <BillVoidRefundActions
      bill={makeBill()}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );

  // Translated label present; the old hardcoded English literal absent.
  expect(await screen.findByText("Anular factura")).toBeInTheDocument();
  expect(screen.queryByText("Void bill")).toBeNull();
});

it("renders the void modal copy through the translation helper", async () => {
  render(
    <BillVoidRefundActions
      bill={makeBill()}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );

  fireEvent.click(await screen.findByText("Anular factura"));

  // Modal warning/copy keys are echoed (not in ES map) — assert the key form
  // shows, proving the literal English string is no longer hardcoded.
  await waitFor(() =>
    expect(
      screen.getByText("billManager.voidRefund.voidModal.warning"),
    ).toBeInTheDocument(),
  );
  // The old hardcoded English warning must be gone.
  expect(
    screen.queryByText(/Voiding cancels the bill and releases the table/),
  ).toBeNull();
});

it("refunds a confirmed alternative payment by alternative_payment_id", async () => {
  (refundBillPayment as jest.Mock).mockResolvedValue({ bill: {} });
  const bill = {
    bill: {
      id: 99,
      bill_number: "B-1",
      status: "partial",
      paid_amount: 12,
      payments: [],
      alternative_payments: [
        {
          id: 7,
          bill_id: 99,
          participant_address: "cashier",
          participant_name: "Cash Guest",
          amount: 12,
          payment_method: "cash",
          status: "confirmed",
          created_at: "2026-06-13T12:00:00Z",
          updated_at: "2026-06-13T12:00:00Z",
        },
      ],
    },
  } as unknown as Parameters<typeof BillVoidRefundActions>[0]["bill"];

  render(
    <BillVoidRefundActions
      bill={bill}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );

  fireEvent.click(await screen.findByText("Reembolsar pago"));
  expect(
    await screen.findByText("billManager.recordPayment.methods.cash"),
  ).toBeInTheDocument();
  expect(
    screen.getByText("billManager.voidRefund.refundModal.explanation"),
  ).toBeInTheDocument();

  // The text field is there only for another reason.
  expect(screen.queryByRole("textbox")).toBeNull();
  fireEvent.click(
    screen.getByText("billManager.voidRefund.refundModal.reasons.other"),
  );
  fireEvent.change(screen.getByRole("textbox"), {
    target: { value: "cash returned" },
  });
  const refundButtons = screen.getAllByText("Reembolsar pago");
  fireEvent.click(refundButtons[refundButtons.length - 1]);

  await waitFor(() =>
    expect(refundBillPayment).toHaveBeenCalledWith(
      99,
      { alternative_payment_id: 7, reason: "cash returned" },
      expect.objectContaining({ idempotencyKey: expect.any(String) }),
    ),
  );
});

it("refunds with a one-tap reason", async () => {
  (refundBillPayment as jest.Mock).mockClear().mockResolvedValue({ bill: {} });
  const bill = {
    bill: {
      id: 99,
      bill_number: "B-1",
      status: "paid",
      paid_amount: 12,
      payments: [],
      alternative_payments: [
        { id: 7, amount: 12, payment_method: "cash", status: "confirmed" },
      ],
    },
  } as unknown as Parameters<typeof BillVoidRefundActions>[0]["bill"];
  render(
    <BillVoidRefundActions
      bill={bill}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );
  fireEvent.click(await screen.findByText("Reembolsar pago"));
  const mistake = "billManager.voidRefund.refundModal.reasons.mistake";
  const submit = () => {
    const all = screen.getAllByRole("button", { name: "Reembolsar pago" });
    return all[all.length - 1];
  };
  await screen.findByText(mistake);
  expect(submit()).toBeDisabled();
  fireEvent.click(screen.getByText(mistake));
  expect(screen.getByRole("button", { name: mistake })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  fireEvent.click(submit());
  await waitFor(() =>
    expect(refundBillPayment).toHaveBeenCalledWith(
      99,
      { alternative_payment_id: 7, reason: mistake },
      expect.anything(),
    ),
  );
});

it("names the steps of a crypto refund in the log", async () => {
  (getBillAudit as jest.Mock).mockResolvedValueOnce({
    entries: ["request", "approve", "reject", "submit"].map((action, id) => ({
      id,
      action,
      target_type: "payment",
      created_at: "2026-06-13T12:00:00Z",
    })),
  });
  render(
    <BillVoidRefundActions
      bill={makeBill()}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );
  for (const action of ["request", "approve", "reject", "submit"]) {
    expect(
      await screen.findByText(`billManager.voidRefund.audit.${action}`),
    ).toBeInTheDocument();
  }
});

it("does not call a refused void a void", async () => {
  (getBillAudit as jest.Mock).mockResolvedValueOnce({
    entries: [
      {
        id: 1,
        action: "void_refused",
        target_type: "bill",
        created_at: "2026-06-13T12:00:00Z",
      },
    ],
  });
  render(
    <BillVoidRefundActions
      bill={makeBill()}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );
  expect(
    await screen.findByText("billManager.voidRefund.audit.refused"),
  ).toBeInTheDocument();
  expect(screen.queryByText("billManager.voidRefund.audit.void")).toBeNull();
});

it("offers an interrupted card refund again and explains a refusal", async () => {
  const toast = (await import("react-hot-toast")).default;
  const showError = jest.spyOn(toast, "error").mockReturnValue("");
  (refundBillPayment as jest.Mock).mockReset().mockRejectedValue({
    isAxiosError: true,
    response: {
      status: 409,
      data: { error: "backend English", code: "refund_state_unknown" },
    },
  });
  const bill = makeBill();
  bill.bill.payments = [
    { id: 7, status: "refund_pending", payment_method: "stripe", amount: 5 },
  ] as unknown as typeof bill.bill.payments;
  render(
    <BillVoidRefundActions
      bill={bill}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );

  fireEvent.click(await screen.findByText("Reembolsar pago"));
  expect(
    await screen.findByText("billManager.voidRefund.refundModal.unfinished"),
  ).toBeInTheDocument();
  fireEvent.click(
    screen.getByText("billManager.voidRefund.refundModal.reasons.other"),
  );
  fireEvent.change(screen.getByRole("textbox"), {
    target: { value: "try again" },
  });
  const refundButtons = screen.getAllByText("Reembolsar pago");
  fireEvent.click(refundButtons[refundButtons.length - 1]);

  await waitFor(() =>
    expect(showError).toHaveBeenCalledWith(
      "billManager.voidRefund.errors.refundStateUnknown",
    ),
  );
  expect(refundBillPayment).toHaveBeenCalledWith(
    99,
    { payment_id: 7, reason: "try again" },
    expect.anything(),
  );
  showError.mockRestore();
});

it("renders audit timestamps in business timezone, not device local time (R17)", async () => {
  // 18:30 UTC → 15:30 in Buenos Aires (UTC-3). The audit log must show the
  // business wall-clock, never the operator device's local time.
  (getBillAudit as jest.Mock).mockResolvedValueOnce({
    entries: [
      {
        id: 1,
        action: "void",
        target_type: "bill",
        reason: "duplicate charge",
        pin_present: true,
        created_at: "2026-06-13T18:30:00Z",
      },
    ],
  });

  render(
    <BillVoidRefundActions
      bill={makeBill()}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
      businessTimezone="America/Argentina/Buenos_Aires"
    />,
  );

  // Wait for the audit reason to appear (proves the entry rendered).
  await screen.findByText("duplicate charge");

  // Business-time wall clock (15:30) present; the raw UTC hour (18:30) absent.
  expect(screen.getByText(/15:30/)).toBeInTheDocument();
  expect(screen.queryByText(/18:30/)).toBeNull();
});

it("shows an error with retry when the void/refund log cannot be loaded", async () => {
  jest.spyOn(console, "error").mockImplementation(() => {});
  (getBillAudit as jest.Mock)
    .mockRejectedValueOnce(new Error("403"))
    .mockResolvedValueOnce({ entries: [] });
  render(
    <BillVoidRefundActions
      bill={makeBill()}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );

  fireEvent.click(
    await screen.findByRole("button", {
      name: "billManager.voidRefund.audit.loadError.retry",
    }),
  );
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  (console.error as jest.Mock).mockRestore();
});

it("hides void and refund from staff without bills:refund", async () => {
  mockStaff.isStaff = true;
  mockStaff.permissions = ["bills:read"];
  const bill = makeBill();
  bill.bill.payments = [
    { id: 7, status: "confirmed", payment_method: "crypto", amount: 5 },
  ] as unknown as typeof bill.bill.payments;
  (getBillAudit as jest.Mock).mockResolvedValueOnce({
    entries: [
      { id: 1, action: "refund", target_type: "bill", reason: "cold food" },
    ],
  });
  render(
    <BillVoidRefundActions
      bill={bill}
      onRefresh={() => {}}
      onCloseParent={() => {}}
      currency="USD"
    />,
  );

  // The log stays readable.
  expect(await screen.findByText("cold food")).toBeInTheDocument();
  expect(screen.queryByRole("button")).toBeNull();
  mockStaff.isStaff = false;
  mockStaff.permissions = [];
});

it("repeats a refund whose answer was lost with the same key", async () => {
  const refund = refundBillPayment as jest.Mock;
  refund.mockReset();
  const bill = {
    bill: {
      id: 99,
      bill_number: "B-1",
      status: "partial",
      paid_amount: 12,
      payments: [],
      alternative_payments: [
        { id: 7, bill_id: 99, amount: 12, payment_method: "cash", status: "confirmed" },
      ],
    },
  } as unknown as Parameters<typeof BillVoidRefundActions>[0]["bill"];
  render(
    <BillVoidRefundActions bill={bill} onRefresh={() => {}} onCloseParent={() => {}} currency="USD" />,
  );
  fireEvent.click(await screen.findByText("Reembolsar pago"));
  fireEvent.click(
    screen.getByText("billManager.voidRefund.refundModal.reasons.other"),
  );
  fireEvent.change(await screen.findByRole("textbox"), { target: { value: "wrong dish" } });
  const press = async (times: number) => {
    const buttons = screen.getAllByText("Reembolsar pago");
    fireEvent.click(buttons[buttons.length - 1]);
    await waitFor(() => expect(refund).toHaveBeenCalledTimes(times));
    if (times < 4) {
      await waitFor(() =>
        expect(
          buttons[buttons.length - 1].closest("button"),
        ).not.toHaveAttribute("data-loading", "true"),
      );
    }
    return refund.mock.calls[times - 1][2].idempotencyKey;
  };
  refund.mockRejectedValueOnce(new Error("Network Error"));
  const lost = await press(1);
  // The first request is still being worked on: that is no refusal.
  refund.mockRejectedValueOnce(
    Object.assign(new Error("early"), {
      response: { status: 425, data: { error: "Original request still in flight" } },
    }),
  );
  expect(await press(2)).toBe(lost);
  // Refused for good: the next press is a new request.
  refund.mockRejectedValueOnce(
    Object.assign(new Error("no"), { response: { status: 409, data: { error: "no" } } }),
  );
  expect(await press(3)).toBe(lost);
  refund.mockResolvedValueOnce({ bill: {} });
  expect(await press(4)).not.toBe(lost);
});
