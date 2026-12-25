/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const mockToastError = jest.fn();
jest.mock("@/hooks/useSSEEvents", () => ({ useSSEEvents: jest.fn() }));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: (m: string) => mockToastError(m) },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es" }),
}));
const mockMarkPayment = jest.fn((..._args: unknown[]) =>
  Promise.resolve({ success: true }),
);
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
    getCurrent: jest.fn().mockResolvedValue({ session: { status: "open" } }),
  },
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ isStaff: false, permissions: [] }),
}));
jest.mock("@/components/business/payments/MercadoPagoPointCharge", () => ({
  MercadoPagoPointCharge: () => null,
}));
jest.mock("@/components/business/payments/MercadoPagoQRCharge", () => ({
  MercadoPagoQRCharge: () => null,
}));

import { BillRecordPayment } from "../BillRecordPayment";

async function submitTyped(typed: string, currency: string, tip = "") {
  const user = userEvent.setup();
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency={currency}
      remainingAmount={3000}
      onPaymentRecorded={jest.fn()}
      tString={(k: string) => k}
      businessId={7}
    />,
  );
  await user.click(
    screen.getByRole("button", { name: "recordPayment.actions.record" }),
  );
  const amount = screen.getByLabelText("recordPayment.modal.cashReceived");
  await user.clear(amount);
  await user.type(amount, typed);
  if (tip) {
    await user.type(screen.getByLabelText("recordPayment.modal.tip"), tip);
  }
  const submit = screen.getByRole("button", {
    name: "recordPayment.modal.submit",
  });
  await waitFor(() => expect(submit).toBeEnabled());
  // A real click blurs the field first, which is what rewrote the amount.
  await user.click(submit);
  return amount;
}

beforeEach(() => jest.clearAllMocks());

it.each(["1.500", "1,500"])(
  "refuses %p in ARS instead of recording 1.50",
  async (typed) => {
    const amount = await submitTyped(typed, "ARS");
    expect(mockToastError).toHaveBeenCalledWith(
      "recordPayment.errors.amountInvalid",
    );
    expect(mockMarkPayment).not.toHaveBeenCalled();
    expect(amount).toHaveValue(typed);
  },
);

it("refuses an ambiguous tip", async () => {
  await submitTyped("2000", "ARS", "1.500");
  expect(mockToastError).toHaveBeenCalledWith("recordPayment.errors.tipInvalid");
  expect(mockMarkPayment).not.toHaveBeenCalled();
});

it("records 1.500 as 1500 in a currency without decimals", async () => {
  await submitTyped("1.500", "CLP");
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(1));
  expect(mockMarkPayment.mock.calls[0][1]).toBe("1500.00");
});
