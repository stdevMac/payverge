/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";

jest.mock("@/hooks/useSSEEvents", () => ({ useSSEEvents: jest.fn() }));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));
const mockMarkPayment = jest.fn(() => Promise.resolve({ success: true }));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    pendingPayments: [],
    loading: false,
    markPayment: mockMarkPayment,
    refresh: jest.fn(),
  }),
}));
jest.mock("@/api/cashRegister", () => ({
  __esModule: true,
  cashRegisterApi: {
    getCurrent: jest.fn().mockResolvedValue({
      session: { status: "open" },
      unassigned_cash_total: 0,
      unassigned_cash_count: 0,
    }),
  },
}));
const mockPoint = jest.fn((_props: object) => null);
const mockQR = jest.fn((_props: object) => null);
let mockStaff = { isStaff: false, permissions: [] as string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
jest.mock("@/components/business/payments/MercadoPagoPointCharge", () => ({
  MercadoPagoPointCharge: (props: object) => mockPoint(props),
}));
jest.mock("@/components/business/payments/MercadoPagoQRCharge", () => ({
  MercadoPagoQRCharge: (props: object) => mockQR(props),
}));

import { BillRecordPayment } from "../BillRecordPayment";

it("offers print and done when the payment settles the balance", async () => {
  const onPrintReceipt = jest.fn();
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={20}
      onPaymentRecorded={jest.fn()}
      tString={(k: string) => k}
      businessId={7}
      canPrint
      onPrintReceipt={onPrintReceipt}
    />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.actions.record" }),
  );
  // amount defaults to the full remaining (20.00) — submit as-is once the
  // cash session lookup confirms an open drawer.
  const submit = screen.getByRole("button", {
    name: "recordPayment.modal.submit",
  });
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  const settled = await screen.findByTestId("record-payment-settled");
  expect(settled).toBeInTheDocument();
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.settled.print" }),
  );
  expect(onPrintReceipt).toHaveBeenCalled();
  // Paying in full ends the bill, so there is nothing left to close.
  expect(
    screen.queryByRole("button", { name: "recordPayment.settled.closeBill" }),
  ).toBeNull();
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.settled.done" }),
  );
  await waitFor(() =>
    expect(screen.queryByTestId("record-payment-settled")).toBeNull(),
  );
});

it("keeps the settled step when the refreshed bill comes back paid", async () => {
  const onSettledStepChange = jest.fn();
  const element = (remaining: number, status: string) => (
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus={status}
      currency="USD"
      remainingAmount={remaining}
      onPaymentRecorded={jest.fn()}
      tString={(k: string) => k}
      businessId={7}
      canPrint
      onPrintReceipt={jest.fn()}
      onSettledStepChange={onSettledStepChange}
    />
  );
  const view = render(element(20, "open"));
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.actions.record" }),
  );
  const submit = screen.getByRole("button", {
    name: "recordPayment.modal.submit",
  });
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  await screen.findByTestId("record-payment-settled");
  expect(onSettledStepChange).toHaveBeenLastCalledWith(true);

  view.rerender(element(0, "paid"));
  expect(screen.getByTestId("record-payment-settled")).toBeInTheDocument();

  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.settled.done" }),
  );
  await waitFor(() =>
    expect(onSettledStepChange).toHaveBeenLastCalledWith(false),
  );
});

it("does not overwrite a typed amount when the balance changes", async () => {
  const element = (remaining: number) => (
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={remaining}
      onPaymentRecorded={jest.fn()}
      tString={(k: string) => k}
      businessId={7}
    />
  );
  const view = render(element(20));
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.actions.record" }),
  );
  const amount = screen.getByLabelText("recordPayment.modal.cashReceived");
  fireEvent.change(amount, { target: { value: "7.50" } });
  view.rerender(element(15));
  await waitFor(() => expect(amount).toHaveValue("7.50"));
});

it("offers MercadoPago charges only with plugins:payments", () => {
  const element = (
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={20}
      onPaymentRecorded={jest.fn()}
      tString={(k: string) => k}
      businessId={7}
    />
  );
  mockStaff = { isStaff: true, permissions: ["bills:payment"] };
  const { unmount } = render(element);
  expect(mockPoint).toHaveBeenLastCalledWith(
    expect.objectContaining({ canCharge: false }),
  );
  expect(mockQR).toHaveBeenLastCalledWith(
    expect.objectContaining({ canCharge: false }),
  );
  unmount();
  mockStaff.permissions = ["bills:payment", "plugins:payments"];
  render(element);
  expect(mockPoint).toHaveBeenLastCalledWith(
    expect.objectContaining({ canCharge: true }),
  );
  expect(mockQR).toHaveBeenLastCalledWith(
    expect.objectContaining({ canCharge: true }),
  );
});
