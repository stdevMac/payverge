/** @jest-environment jsdom */
/**
 * A rejected payment must be reported in the operator's language. The API
 * layer's `message` is always English, so both payment screens translate the
 * original error.
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { PaymentMethod } from "@/types/alternativePayments";

const mockToastError = jest.fn();
const mockMarkPayment = jest.fn();
const mockPendingPayments = [
  {
    id: "92",
    billId: "387",
    participantName: "Guest",
    participantAddress: "guest",
    amount: "20000000",
    paymentMethod: PaymentMethod.CARD,
    timestamp: Date.now(),
    status: "pending",
  },
];

jest.mock("react-hot-toast", () => {
  const toast = {
    success: jest.fn(),
    error: (...args: unknown[]) => mockToastError(...args),
  };
  return { __esModule: true, default: toast, toast };
});
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    pendingPayments: mockPendingPayments,
    paymentBreakdown: null,
    loading: false,
    markPayment: mockMarkPayment,
    rejectPayment: jest.fn(),
    refresh: jest.fn(),
  }),
}));

import AlternativePaymentManager from "../AlternativePaymentManager";
import { BillRecordPayment } from "../BillRecordPayment";

const screens = [
  {
    name: "BillRecordPayment",
    ui: (
      <BillRecordPayment
        billId={387}
        billNumber="B-387"
        billStatus="open"
        currency="USD"
        remainingAmount={20}
        onPaymentRecorded={jest.fn()}
        tString={(key: string) => key}
      />
    ),
    confirm: /recordPayment\.pending\.confirm/,
    fallback: "recordPayment.errors.failed",
  },
  {
    name: "AlternativePaymentManager",
    ui: <AlternativePaymentManager billId="387" billTotal={20} />,
    confirm: /alternativePaymentManager\.buttons\.confirmPayment/,
    fallback: "alternativePaymentManager.messages.error",
  },
];

describe.each(screens)("$name", ({ ui, confirm, fallback }) => {
  beforeEach(() => jest.clearAllMocks());

  it.each([
    [
      "a coded error",
      { response: { status: 409, data: { code: "CONFLICT" } } },
      /entra en conflicto/,
    ],
    [
      "an uncoded 403 with an English body",
      { response: { status: 403, data: { error: "Forbidden" } } },
      /permiso/,
    ],
    ["an error without a response", new Error("Network Error"), fallback],
  ])("translates %s", async (_label, error, expected) => {
    mockMarkPayment.mockResolvedValue({
      success: false,
      message: "English message",
      error,
    });
    render(ui);
    fireEvent.click(screen.getByRole("button", { name: confirm }));

    await waitFor(() => expect(mockToastError).toHaveBeenCalledTimes(1));
    const shown = mockToastError.mock.calls[0][0];
    if (typeof expected === "string") expect(shown).toBe(expected);
    else expect(shown).toMatch(expected);
  });
});
