/** @jest-environment jsdom */
/**
 * The guest bill's "≈ USDC" estimate advertises a crypto tender. It shows only
 * when the payment options say that this venue takes USDC; those options know
 * the plugin, the settlement address and the instance's crypto switch (see
 * PaymentSection.usdcOffered.test.tsx).
 */
import React from "react";
import { act, render, screen } from "@testing-library/react";

import GuestBill from "@/components/guest/GuestBill";
import { type BillWithItemsResponse } from "@/api/bills";
import { getGuestOrdersByBillNumber } from "@/api/orders";
import { asDollars } from "@/types/money";

jest.mock("@/api/bills", () => ({
  getOpenBillByTableCode: jest.fn(),
  getBillByNumber: jest.fn(),
  // Real fallback behavior: token-first, bill_number for pre-migration bills.
  guestBillRef: (b: { bill_number: string; public_token?: string }) =>
    b.public_token || b.bill_number,
  tryGuestBillRef: (b: { bill_number: string; public_token?: string }) =>
    b.public_token?.trim() || b.bill_number || null,
  isActiveBillStatus: (status: string | undefined) =>
    status === "open" || status === "partial",
}));

jest.mock("@/api/orders", () => ({
  getGuestOrdersByBillNumber: jest.fn(),
}));

jest.mock("@/hooks/usePolling", () => ({
  usePolling: () => ({
    startPolling: jest.fn(),
    stopPolling: jest.fn(),
    isPolling: false,
  }),
}));

jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({ t: (key: string) => key }),
}));

jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => ({ customer: null, isAuthenticated: false }),
}));

let mockReport: ((offered: boolean) => void) | undefined;
jest.mock("@/components/guest/PaymentSection", () => {
  const MockPaymentSection = ({
    onUSDCOfferedChange,
  }: {
    onUSDCOfferedChange?: (offered: boolean) => void;
  }) => {
    mockReport = onUSDCOfferedChange;
    return <div data-testid="payment-section" />;
  };
  MockPaymentSection.displayName = "MockPaymentSection";
  return MockPaymentSection;
});

jest.mock("@/components/common/CurrencyConverter", () => {
  const CurrencyPrice = ({ amount }: { amount: number }) => (
    <span data-testid="price">{amount}</span>
  );
  return {
    __esModule: true,
    default: ({
      amount,
      showUSDCConversion,
    }: {
      amount: number;
      showUSDCConversion?: boolean;
    }) => (
      <span
        data-testid="total-converter"
        data-usdc={showUSDCConversion ? "on" : "off"}
      >
        {amount}
      </span>
    ),
    CurrencyPrice,
  };
});

const taxedBill: BillWithItemsResponse = {
  bill: {
    id: 1,
    business_id: 42,
    table_id: 3,
    bill_number: "B42-tax",
    notes: "",
    items: "[]",
    subtotal: asDollars(40),
    tax_amount: asDollars(3.2),
    service_fee_amount: asDollars(0),
    total_amount: asDollars(43.2),
    paid_amount: asDollars(0),
    tip_amount: asDollars(0),
    currency: "USD",
    status: "open",
    settlement_address: "0x123",
    tipping_address: "0x456",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  },
  items: [],
};

function renderBill() {
  render(
    <GuestBill
      bill={taxedBill}
      business={
        { id: 42, name: "Cafe", tax_rate: 8, service_fee_rate: 0 } as any
      }
      tableCode="T1"
      selectedLanguage="en"
      onPaymentComplete={jest.fn()}
    />,
  );
}

describe("GuestBill USDC estimate", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    (getGuestOrdersByBillNumber as jest.Mock).mockResolvedValue({
      orders: [],
      total: 0,
    });
  });

  it("shows the estimate only once the venue is known to take USDC", async () => {
    renderBill();
    const total = await screen.findByTestId("total-converter");
    expect(total).toHaveAttribute("data-usdc", "off");

    act(() => mockReport?.(true));
    expect(screen.getByTestId("total-converter")).toHaveAttribute(
      "data-usdc",
      "on",
    );
  });

  it("keeps it hidden when the venue does not take USDC", async () => {
    renderBill();
    await screen.findByTestId("total-converter");
    act(() => mockReport?.(false));
    expect(screen.getByTestId("total-converter")).toHaveAttribute(
      "data-usdc",
      "off",
    );
  });
});
