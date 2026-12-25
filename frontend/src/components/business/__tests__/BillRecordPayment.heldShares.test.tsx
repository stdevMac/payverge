/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));
const mockMarkPayment = jest.fn();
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

const refused = (code: string) => ({
  success: false,
  error: { response: { status: 409, data: { code } } },
});

async function submitPayment() {
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={40}
      onPaymentRecorded={jest.fn()}
      tString={(key: string) => key}
      businessId={7}
    />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.actions.record" }),
  );
  fireEvent.change(screen.getByTestId("record-payment-amount"), {
    target: { value: "20" },
  });
  const submit = screen.getByRole("button", {
    name: "recordPayment.modal.submit",
  });
  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
}

beforeEach(() => jest.clearAllMocks());

it("says guests hold shares and records the payment in their place", async () => {
  mockMarkPayment
    .mockResolvedValueOnce(refused("split_share_conflict"))
    .mockResolvedValueOnce({ success: true });
  await submitPayment();

  expect(
    await screen.findByText("recordPayment.heldShares.held"),
  ).toBeInTheDocument();
  expect(toast.error).not.toHaveBeenCalled();
  expect(mockMarkPayment.mock.calls[0][4]).not.toHaveProperty(
    "releaseHeldShares",
  );

  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.heldShares.release" }),
  );
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(2));
  expect(mockMarkPayment.mock.calls[1][1]).toBe("20.00");
  expect(mockMarkPayment.mock.calls[1][4]).toMatchObject({
    releaseHeldShares: true,
  });
  await waitFor(() => expect(toast.success).toHaveBeenCalled());
});

it("asks staff to wait while a guest pays a share online", async () => {
  mockMarkPayment
    .mockResolvedValueOnce(refused("split_share_conflict"))
    .mockResolvedValueOnce(refused("online_checkout_in_progress"));
  await submitPayment();
  fireEvent.click(
    await screen.findByRole("button", {
      name: "recordPayment.heldShares.release",
    }),
  );
  expect(
    await screen.findByText("recordPayment.heldShares.payingOnline"),
  ).toBeInTheDocument();
  expect(
    screen.getByRole("button", { name: "recordPayment.heldShares.retry" }),
  ).toBeInTheDocument();
  expect(toast.success).not.toHaveBeenCalled();
});
