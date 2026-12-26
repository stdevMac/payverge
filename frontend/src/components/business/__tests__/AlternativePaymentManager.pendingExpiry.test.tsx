/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { PaymentMethod } from "@/types/alternativePayments";
import { ALTERNATIVE_PAYMENT_REQUEST_MAX_AGE_MS } from "@/lib/alternativePaymentExpiry";

const now = Date.parse("2026-08-14T15:00:00.000Z");
const mockPending = {
  payments: [] as Array<{
    id: string;
    billId: string;
    participantName: string;
    participantAddress: string;
    amount: string;
    paymentMethod: PaymentMethod;
    timestamp: number;
    status: "pending";
  }>,
};

jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) =>
    key.endsWith("pendingPayments.requestRef") ? "Request #{id}" : key,
}));
const mockMarkPayment = jest.fn();
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    get pendingPayments() {
      return mockPending.payments;
    },
    paymentBreakdown: null,
    loading: false,
    markPayment: (...args: unknown[]) => mockMarkPayment(...args),
    rejectPayment: jest.fn(),
  }),
}));

import { toast } from "react-hot-toast";
import AlternativePaymentManager from "../AlternativePaymentManager";

beforeEach(() => {
  jest.useFakeTimers();
  jest.setSystemTime(now);
  mockPending.payments = [];
});

afterEach(() => {
  jest.useRealTimers();
});

it("disables confirm on the standalone manager when the request is older than 24h", () => {
  mockPending.payments = [
    {
      id: "91",
      billId: "387",
      participantName: "Walk-up guest",
      participantAddress: "guest",
      amount: "18040000",
      paymentMethod: PaymentMethod.CARD,
      timestamp: now - ALTERNATIVE_PAYMENT_REQUEST_MAX_AGE_MS - 60 * 60 * 1000,
      status: "pending",
    },
  ];

  render(
    <AlternativePaymentManager billId="387" billTotal={36.08} currency="USD" />,
  );

  expect(screen.getByTestId("pending-payment-expired")).toBeInTheDocument();
  expect(
    screen.getByRole("button", {
      name: /alternativePaymentManager\.buttons\.confirmPayment/,
    }),
  ).toBeDisabled();
  expect(screen.getByText("Request #91")).toBeInTheDocument();
});

it("distinguishes two otherwise identical pending requests by request id", () => {
  mockPending.payments = [
    {
      id: "91",
      billId: "387",
      participantName: "Walk-up guest",
      participantAddress: "guest",
      amount: "18040000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: now - 60 * 1000,
      status: "pending",
    },
    {
      id: "92",
      billId: "387",
      participantName: "Walk-up guest",
      participantAddress: "guest",
      amount: "18040000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: now - 60 * 1000,
      status: "pending",
    },
  ];

  render(
    <AlternativePaymentManager billId="387" billTotal={36.08} currency="USD" />,
  );

  expect(screen.getAllByRole("button", { name: /Request #91/ })).toHaveLength(2);
  expect(screen.getAllByRole("button", { name: /Request #92/ })).toHaveLength(2);
});

it("does not show our own reference as the name of a guest", () => {
  mockPending.payments = [
    {
      id: "93",
      billId: "387",
      participantName: "",
      participantAddress: "guest_split_share:3104",
      amount: "18040000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: now - 60 * 1000,
      status: "pending",
    },
  ];
  render(
    <AlternativePaymentManager billId="387" billTotal={36.08} currency="USD" />,
  );
  expect(
    screen.getByText("billManager.recordPayment.pending.guest"),
  ).toBeInTheDocument();
  expect(screen.queryByText(/guest_|3104/)).toBeNull();
});

it("asks before it takes the money that guests are holding", async () => {
  mockMarkPayment
    .mockResolvedValueOnce({
      success: false,
      error: { response: { status: 409, data: { code: "split_share_conflict" } } },
    })
    .mockResolvedValueOnce({ success: true });
  render(
    <AlternativePaymentManager billId="387" billTotal={36} currency="USD" />,
  );
  fireEvent.click(
    screen.getByText("alternativePaymentManager.buttons.addPayment"),
  );
  fireEvent.change(screen.getByTestId("alt-payment-amount"), {
    target: { value: "36" },
  });
  await act(async () => {
    fireEvent.click(
      screen.getByText("alternativePaymentManager.buttons.markPaid"),
    );
  });
  expect(mockMarkPayment.mock.calls[0][4]).not.toHaveProperty(
    "releaseHeldShares",
  );
  await act(async () => {
    fireEvent.click(
      screen.getByText("billManager.recordPayment.heldShares.release"),
    );
  });
  expect(mockMarkPayment.mock.calls[1][1]).toBe("36.00");
  expect(mockMarkPayment.mock.calls[1][4]).toMatchObject({
    releaseHeldShares: true,
  });
});

it("says why a request cannot be confirmed while its share is paid online", async () => {
  mockPending.payments = [
    {
      id: "94",
      billId: "387",
      participantName: "Ana",
      participantAddress: "guest",
      amount: "18040000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: now - 60 * 1000,
      status: "pending",
    },
  ];
  mockMarkPayment.mockResolvedValueOnce({
    success: false,
    error: { response: { status: 409, data: { code: "online_checkout_in_progress" } } },
  });
  render(
    <AlternativePaymentManager billId="387" billTotal={36.08} currency="USD" />,
  );
  await act(async () => {
    fireEvent.click(
      screen.getByRole("button", {
        name: /alternativePaymentManager\.buttons\.confirmPayment/,
      }),
    );
  });
  expect(toast.error).toHaveBeenCalledWith(
    "billManager.recordPayment.heldShares.payingOnline",
  );
});

it("offers to free the shares that leave no room for a request", async () => {
  mockPending.payments = [
    {
      id: "95",
      billId: "387",
      participantName: "Ana",
      participantAddress: "guest",
      amount: "18040000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: now - 60 * 1000,
      status: "pending",
    },
  ];
  mockMarkPayment.mockClear();
  mockMarkPayment
    .mockResolvedValueOnce({
      success: false,
      error: { response: { status: 409, data: { code: "split_share_conflict" } } },
    })
    .mockResolvedValueOnce({ success: true });
  render(
    <AlternativePaymentManager billId="387" billTotal={36.08} currency="USD" />,
  );
  await act(async () => {
    fireEvent.click(
      screen.getByRole("button", {
        name: /alternativePaymentManager\.buttons\.confirmPayment/,
      }),
    );
  });
  await act(async () => {
    fireEvent.click(
      screen.getByRole("button", {
        name: "billManager.recordPayment.heldShares.release",
      }),
    );
  });
  expect(mockMarkPayment.mock.calls[1][3]).toBe("95");
  expect(mockMarkPayment.mock.calls[1][4]).toMatchObject({
    releaseHeldShares: true,
  });
});
