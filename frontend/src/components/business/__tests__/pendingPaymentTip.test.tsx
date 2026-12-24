/** @jest-environment jsdom */
/**
 * A guest can add a tip to a pay-at-cashier request. Confirming it books the
 * amount plus the tip in the register, so staff must see that sum.
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const mockMarkPayment = jest.fn(() => Promise.resolve({ success: true }));
const mockPending = { tipAmount: undefined as string | undefined };

jest.mock("react-hot-toast", () => {
  const toast = { success: jest.fn(), error: jest.fn() };
  return { __esModule: true, default: toast, toast };
});
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) =>
    key.endsWith("includesTip") ? "Includes a {tip} tip" : key,
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    pendingPayments: [
      {
        id: "92",
        billId: "387",
        participantName: "Guest",
        participantAddress: "guest",
        amount: "50000000",
        tipAmount: mockPending.tipAmount,
        paymentMethod: 2, // PaymentMethod.CARD (not importable inside jest.mock)
        timestamp: Date.now(),
        status: "pending",
      },
    ],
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
        remainingAmount={100}
        onPaymentRecorded={jest.fn()}
        tString={(key: string) =>
          key.endsWith("includesTip") ? "Includes a {tip} tip" : key
        }
      />
    ),
    confirm: /recordPayment\.pending\.confirm/,
  },
  {
    name: "AlternativePaymentManager",
    ui: <AlternativePaymentManager billId="387" billTotal={100} />,
    confirm: /alternativePaymentManager\.buttons\.confirmPayment/,
  },
];

describe.each(screens)("$name", ({ ui, confirm }) => {
  beforeEach(() => jest.clearAllMocks());

  it("shows the amount plus the tip, and still confirms the amount alone", async () => {
    mockPending.tipAmount = "10000000";
    render(ui);

    expect(screen.getByText(/\$60\.00/)).toBeInTheDocument();
    expect(screen.getByTestId("pending-payment-tip")).toHaveTextContent(
      "Includes a $10.00 tip",
    );

    fireEvent.click(screen.getByRole("button", { name: confirm }));
    await waitFor(() => expect(mockMarkPayment).toHaveBeenCalled());
    expect((mockMarkPayment.mock.calls[0] as unknown[])[1]).toBe("50.00");
  });

  it("does not mention a tip when there is none", () => {
    mockPending.tipAmount = undefined;
    render(ui);

    expect(screen.getByText(/\$50\.00/)).toBeInTheDocument();
    expect(screen.queryByTestId("pending-payment-tip")).toBeNull();
  });
});
