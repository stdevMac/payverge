/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const mockRejectPayment = jest.fn(() =>
  Promise.resolve({ success: true, status: "rejected" as const }),
);
const mockRefresh = jest.fn();
const mockMarkPayment = jest.fn();

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    pendingPayments: [
      {
        id: "17",
        billId: "5",
        participantName: "Jane",
        participantAddress: "guest",
        amount: "12500000",
        paymentMethod: 1,
        timestamp: Date.now(),
        status: "pending",
      },
    ],
    loading: false,
    markPayment: mockMarkPayment,
    rejectPayment: mockRejectPayment,
    refresh: mockRefresh,
  }),
}));

import toast from "react-hot-toast";
import { BillRecordPayment } from "../BillRecordPayment";

it("lets an authorized operator reject a pending alternative-payment request", async () => {
  const onPaymentRecorded = jest.fn();
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={20}
      onPaymentRecorded={onPaymentRecorded}
      tString={(key: string) => key}
    />,
  );

  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.pending.reject" }),
  );

  await waitFor(() => expect(mockRejectPayment).toHaveBeenCalledWith("17"));
  expect(onPaymentRecorded).toHaveBeenCalledTimes(1);
  expect(mockRefresh).toHaveBeenCalled();
});

it("says why a request cannot be confirmed while its share is paid online", async () => {
  mockMarkPayment.mockResolvedValueOnce({
    success: false,
    error: { response: { status: 409, data: { code: "online_checkout_in_progress" } } },
  });
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={20}
      onPaymentRecorded={jest.fn()}
      tString={(key: string) => key}
    />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.pending.confirm" }),
  );
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith("recordPayment.heldShares.payingOnline"),
  );
});

it("offers to free the shares that leave no room for a request", async () => {
  mockMarkPayment.mockReset();
  mockMarkPayment
    .mockResolvedValueOnce({
      success: false,
      error: { response: { status: 409, data: { code: "split_share_conflict" } } },
    })
    .mockResolvedValueOnce({ success: true });
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus="open"
      currency="USD"
      remainingAmount={20}
      onPaymentRecorded={jest.fn()}
      tString={(key: string) => key}
    />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.pending.confirm" }),
  );
  fireEvent.click(
    await screen.findByRole("button", {
      name: "recordPayment.heldShares.release",
    }),
  );
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(2));
  expect(mockMarkPayment.mock.calls[0][4]).toBeUndefined();
  expect(mockMarkPayment.mock.calls[1][3]).toBe("17");
  expect(mockMarkPayment.mock.calls[1][4]).toEqual({ releaseHeldShares: true });
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "recordPayment.heldShares.release" }),
    ).toBeNull(),
  );
});
