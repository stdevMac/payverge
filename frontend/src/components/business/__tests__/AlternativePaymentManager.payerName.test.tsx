/** @jest-environment jsdom */
/**
 * The name of a payment is a person's name. A bill's number stored there reads
 * like a payer in the payment history and its export.
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { PaymentMethod } from "@/types/alternativePayments";

const mockMarkPayment = jest.fn();
let mockPending: unknown[] = [];

jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    paymentBreakdown: null,
    pendingPayments: mockPending,
    loading: false,
    markPayment: mockMarkPayment,
    rejectPayment: jest.fn(),
  }),
}));

import AlternativePaymentManager from "../AlternativePaymentManager";

const k = (key: string) => `alternativePaymentManager.${key}`;

function open() {
  render(
    <AlternativePaymentManager
      billId="755"
      billTotal={20}
      currency="USD"
    />,
  );
}

function recordTen(name?: string) {
  fireEvent.click(screen.getByRole("button", { name: k("buttons.addPayment") }));
  if (name !== undefined) {
    fireEvent.change(screen.getByLabelText(k("modal.fields.note.label")), {
      target: { value: name },
    });
  }
  fireEvent.change(screen.getByLabelText(k("fields.amount.label")), {
    target: { value: "10" },
  });
  fireEvent.click(screen.getByRole("button", { name: k("buttons.markPaid") }));
}

beforeEach(() => {
  mockPending = [];
  mockMarkPayment.mockReset().mockResolvedValue({ success: true });
});

it("sends no name when staff typed none", async () => {
  open();
  recordTen();
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(1));
  expect(mockMarkPayment.mock.calls[0][4]).toEqual({});
});

it("sends the typed name", async () => {
  open();
  recordTen(" Jane ");
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(1));
  expect(mockMarkPayment.mock.calls[0][4]).toEqual({ participantName: "Jane" });
});

it("sends no name when it confirms a request of a guest without one", async () => {
  mockPending = [
    {
      id: "92",
      billId: "755",
      participantAddress: "guest",
      amount: "20000000",
      paymentMethod: PaymentMethod.CARD,
      timestamp: Date.now(),
      status: "pending",
    },
  ];
  open();
  fireEvent.click(
    screen.getByRole("button", { name: /buttons\.confirmPayment/ }),
  );
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(1));
  expect(mockMarkPayment.mock.calls[0][3]).toBe("92");
  expect(mockMarkPayment.mock.calls[0][4]).toEqual({});
});
