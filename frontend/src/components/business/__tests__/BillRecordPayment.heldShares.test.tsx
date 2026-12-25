/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";

jest.mock("@/hooks/useSSEEvents", () => ({ useSSEEvents: jest.fn() }));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));
const mockMarkPayment = jest.fn();
const mockRefresh = jest.fn();
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    pendingPayments: [],
    loading: false,
    markPayment: mockMarkPayment,
    refresh: mockRefresh,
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

import { useSSEEvents } from "@/hooks/useSSEEvents";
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

it("puts the question beside the buttons, not at the end of the long form", async () => {
  mockMarkPayment.mockResolvedValueOnce(refused("split_share_conflict"));
  await submitPayment();
  const question = await screen.findByTestId("record-payment-held-shares");
  expect(question.closest("form")).toBeNull();
});

describe("payment for one reserved share", () => {
  const share = { id: 31, amount: 12.5, name: "Ana" };
  const onPaymentRecorded = jest.fn();
  const open = async (amount?: string) => {
    render(
      <BillRecordPayment
        billId={5}
        billNumber="B-5"
        billStatus="open"
        currency="USD"
        remainingAmount={40}
        onPaymentRecorded={onPaymentRecorded}
        tString={(key: string) => key}
        businessId={7}
        share={share}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "recordPayment.actions.record" }),
    );
    if (amount) {
      fireEvent.change(screen.getByTestId("record-payment-amount"), {
        target: { value: amount },
      });
    }
    return screen.getByRole("button", { name: "recordPayment.modal.submit" });
  };

  it("names the share, so its guest is not asked again", async () => {
    mockMarkPayment.mockResolvedValueOnce({ success: true });
    const submit = await open();
    await waitFor(() => expect(submit).toBeEnabled());
    fireEvent.click(submit);
    await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(1));
    expect(mockMarkPayment.mock.calls[0][1]).toBe("12.50");
    expect(mockMarkPayment.mock.calls[0][4]).toMatchObject({
      splitShareId: 31,
      participantName: "Ana",
    });
  });

  it("is not taken in part", async () => {
    await open("10");
    expect(
      screen.getByText("recordPayment.errors.shareAmount"),
    ).toBeInTheDocument();
  });

  it("closes and reloads the bill when the share was just paid", async () => {
    mockMarkPayment.mockResolvedValueOnce(refused("split_share_conflict"));
    const submit = await open();
    await waitFor(() => expect(submit).toBeEnabled());
    fireEvent.click(submit);
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("recordPayment.errors.shareGone"),
    );
    expect(onPaymentRecorded).toHaveBeenCalled();
    expect(screen.queryByTestId("record-payment-held-shares")).toBeNull();
  });
});

it("shows a request of a guest at once", () => {
  mockRefresh.mockClear();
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
  const { onEvent } = (useSSEEvents as jest.Mock).mock.lastCall[0];
  onEvent({ type: "payment.pending", data: { bill_id: 6 } });
  onEvent({ type: "order.created", data: { bill_id: 5 } });
  expect(mockRefresh).not.toHaveBeenCalled();
  onEvent({ type: "payment.pending", data: { bill_id: 5 } });
  expect(mockRefresh).toHaveBeenCalledTimes(1);
});

it("keeps a refunded payment in the list, marked", () => {
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={0}
      onPaymentRecorded={jest.fn()}
      tString={(key: string) => key}
      businessId={7}
      alternativePayments={
        [
          {
            id: 1,
            status: "refunded",
            payment_method: "cash",
            amount: 40,
            created_at: "2026-12-25T10:00:00Z",
          },
        ] as never
      }
    />,
  );
  expect(screen.getByText("recordPayment.ledger.refunded")).toBeInTheDocument();
  expect(screen.getByText(/40\.00/)).toHaveClass("line-through");
});
