/** @jest-environment jsdom */
import React from "react";
import { act, render } from "@testing-library/react";

import GuestBill from "@/components/guest/GuestBill";
import { type BillWithItemsResponse } from "@/api/bills";
import { checkInCustomerToTable } from "@/api/customerTable";
import { asDollars } from "@/types/money";

jest.mock("@/api/bills", () => ({
  getOpenBillByTableCode: jest.fn(),
  getBillByNumber: jest.fn(),
  guestBillRef: (b: { bill_number: string }) => b.bill_number,
  tryGuestBillRef: (b: { bill_number: string }) => b.bill_number,
  isActiveBillStatus: (status: string | undefined) =>
    status === "open" || status === "partial",
}));
jest.mock("@/api/orders", () => ({
  getGuestOrdersByBillNumber: jest.fn().mockResolvedValue({ orders: [], total: 0 }),
}));
jest.mock("@/api/customerTable", () => ({
  checkInCustomerToTable: jest.fn(),
}));
jest.mock("@/api/crm", () => ({
  crmAPI: { getBusinesses: jest.fn().mockResolvedValue([]) },
}));
jest.mock("@/api/loyalty", () => ({
  getLoyaltyRate: jest.fn().mockResolvedValue(0),
}));
jest.mock("@/hooks/usePolling", () => {
  const polling = {
    startPolling: jest.fn(),
    stopPolling: jest.fn(),
    isPolling: false,
  };
  return { usePolling: () => polling };
});
jest.mock("@/i18n/GuestTranslationProvider", () => {
  const translation = { t: (key: string) => key };
  return { useGuestTranslation: () => translation };
});

let mockCustomer: { id: number } | null = null;
jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => ({
    customer: mockCustomer,
    isAuthenticated: !!mockCustomer,
  }),
}));
jest.mock("@/components/guest/PaymentSection", () => {
  const MockPaymentSection = () => null;
  return MockPaymentSection;
});
jest.mock("@/components/common/CurrencyConverter", () => ({
  __esModule: true,
  default: () => null,
  CurrencyPrice: () => null,
}));

const member = { id: 9 };
const mockedCheckIn = checkInCustomerToTable as jest.Mock;

const billWith = (status: "open" | "paid", id = 1): BillWithItemsResponse => ({
  bill: {
    id,
    business_id: 42,
    table_id: 3,
    bill_number: "B42",
    notes: "",
    items: "[]",
    subtotal: asDollars(40),
    tax_amount: asDollars(0),
    service_fee_amount: asDollars(0),
    total_amount: asDollars(40),
    paid_amount: asDollars(0),
    tip_amount: asDollars(0),
    currency: "USD",
    status,
    settlement_address: "",
    tipping_address: "",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  },
  items: [],
});

const page = (bill: BillWithItemsResponse, crmEnabled = true) => (
  <GuestBill
    bill={bill}
    business={{ id: 42, name: "Cafe", crm_enabled: crmEnabled } as any}
    tableCode="T1"
    selectedLanguage="en"
    onPaymentComplete={jest.fn()}
  />
);

describe("GuestBill member check-in", () => {
  beforeEach(() => {
    mockCustomer = null;
    mockedCheckIn.mockReset().mockResolvedValue({ bill_attached: true });
  });

  it("links a signed-in member to an open bill once", async () => {
    mockCustomer = member;
    const { rerender } = render(page(billWith("open")));
    await act(async () => {});
    rerender(page(billWith("open")));
    await act(async () => {});
    expect(mockedCheckIn).toHaveBeenCalledTimes(1);
    expect(mockedCheckIn).toHaveBeenCalledWith("T1");
  });

  it("does nothing for a guest, a paid bill or a venue without rewards", async () => {
    const { unmount } = render(page(billWith("open")));
    await act(async () => {});
    unmount();
    mockCustomer = member;
    render(page(billWith("paid")));
    render(page(billWith("open"), false));
    await act(async () => {});
    expect(mockedCheckIn).not.toHaveBeenCalled();
  });
});
