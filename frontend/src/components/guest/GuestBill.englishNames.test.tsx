/** @jest-environment jsdom */
/** A menu written in Spanish has its English names in the translations too. */
import React from "react";
import { render, screen } from "@testing-library/react";
import GuestBill from "@/components/guest/GuestBill";
import { getGuestMenuTranslations } from "@/api/currency";
import { getGuestOrdersByBillNumber } from "@/api/orders";
import { asDollars } from "@/types/money";

jest.mock("@/api/bills", () => ({
  getOpenBillByTableCode: jest.fn(),
  getBillByNumber: jest.fn(),
  guestBillRef: () => "tok",
  tryGuestBillRef: () => "tok",
  isActiveBillStatus: () => true,
}));
jest.mock("@/api/orders", () => ({
  getGuestOrdersByBillNumber: jest.fn().mockResolvedValue({ orders: [], total: 0 }),
  parseOrderItems: (items: string) => JSON.parse(items),
}));
jest.mock("@/api/currency", () => ({
  getGuestMenuTranslations: jest.fn().mockResolvedValue({
    translations: { menu_item: { m1: { name: "Grilled steak" } } },
  }),
}));
jest.mock("@/hooks/usePolling", () => ({ usePolling: () => ({}) }));
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({ t: (key: string) => key, currentLanguage: "en" }),
}));
jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => ({ customer: null, isAuthenticated: false }),
}));
jest.mock("@/components/guest/PaymentSection", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/common/CurrencyConverter", () => ({
  __esModule: true,
  default: () => null,
  CurrencyPrice: () => null,
}));

const renderBill = () =>
  render(
    <GuestBill
      bill={
        {
          bill: {
            id: 1,
            business_id: 42,
            bill_number: "B1",
            subtotal: asDollars(10),
            total_amount: asDollars(10),
            paid_amount: asDollars(0),
            status: "open",
            created_at: "2026-01-01T00:00:00Z",
          },
          items: [
            {
              id: "l1",
              menu_item_id: "m1",
              name: "Bife a la parrilla",
              price: asDollars(10),
              quantity: 1,
              subtotal: asDollars(10),
              options: [],
            },
          ],
        } as any
      }
      business={{ id: 42, name: "Cafe" } as any}
      tableCode="T1"
      selectedLanguage="en"
      onPaymentComplete={jest.fn()}
    />,
  );

it("shows English dish names to an English guest of a Spanish menu", async () => {
  renderBill();
  expect(await screen.findByText("Grilled steak")).toBeInTheDocument();
  expect(getGuestMenuTranslations).toHaveBeenCalledWith("T1", "en");
});

it("names cancelled dishes and the kitchen's reason in the guest's language too", async () => {
  (getGuestOrdersByBillNumber as jest.Mock).mockResolvedValue({
    orders: [
      {
        id: 7,
        status: "cancelled",
        cancel_reason: "Agotado",
        items: JSON.stringify([
          { menu_item_id: "m1", menu_item_name: "Bife de la casa", quantity: 2, subtotal: 20 },
        ]),
      },
    ],
    total: 1,
  });
  renderBill();
  expect(await screen.findByText("orders.cancelReasonSoldOut")).toBeInTheDocument();
  expect(await screen.findAllByText(/Grilled steak/)).toHaveLength(2);
  expect(screen.queryByText(/Bife de la casa/)).toBeNull();
});
