/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
}));
// The lazy menu renders as the list of dish names it was given.
jest.mock("next/dynamic", () => ({
  __esModule: true,
  default: () => {
    const MockDynamic = ({
      categories,
    }: {
      categories?: Array<{ items: Array<{ name: string }> }>;
    }) =>
      categories ? (
        <div data-testid="dishes" data-sections={categories.length}>
          {categories
            .flatMap((category) => category.items)
            .map((item) => item.name)
            .join(",")}
        </div>
      ) : null;
    return MockDynamic;
  },
}));
jest.mock("../../../../components/navigation/PersistentGuestNav", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("../../../../components/guest/CallWaiterButton", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/menu/CategoryTabs", () => ({
  __esModule: true,
  default: () => null,
}));
let mockCart: any = null;
jest.mock("./_components/CartModal", () => ({
  __esModule: true,
  default: (props: any) => {
    mockCart = props;
    return null;
  },
}));

const mockT = (key: string, params?: Record<string, unknown>) =>
  params ? `${key} ${Object.values(params).join(" ")}` : key;
let mockLanguage = "de";
const mockSetBusinessId = jest.fn();
jest.mock("../../../../i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: mockT,
    currentLanguage: mockLanguage,
    setBusinessId: mockSetBusinessId,
  }),
}));
jest.mock("../../../../api/bills", () => ({
  getTableByCode: jest.fn(),
  getOpenBillByTableCode: jest.fn(),
  getBusinessByTableCode: jest.fn(),
  getMenuByTableCode: jest.fn(),
  getBillByNumber: jest.fn(),
  guestBillRef: () => "bill-token",
  tryGuestBillRef: () => "bill-token",
  setBillFiscalCustomerByNumber: jest.fn(),
}));
jest.mock("../../../../api/orders", () => ({
  createGuestOrder: jest.fn(),
  getGuestOrdersByBillNumber: jest.fn(),
  parseOrderItems: () => [],
}));
let mockOnActiveBillChange: (hasActiveBill: boolean) => void = () => {};
jest.mock("@/hooks/useGuestBillSync", () => ({
  useGuestBillSync: (options: {
    onActiveBillChange: (hasActiveBill: boolean) => void;
  }) => {
    mockOnActiveBillChange = options.onActiveBillChange;
    return { connected: false };
  },
}));
jest.mock("react-hot-toast", () => {
  const toast = Object.assign(jest.fn(), { error: jest.fn(), success: jest.fn() });
  return { __esModule: true, default: toast };
});
const mockRefreshQuote = jest.fn();
let mockQuote: { total: number; lines: unknown[] } | null = null;
jest.mock("@/hooks/useOrderQuote", () => ({
  useOrderQuote: () => ({
    quote: mockQuote,
    isPending: false,
    error: null,
    isValid: true,
    blockedLines: [],
    refresh: mockRefreshQuote,
  }),
}));

import toast from "react-hot-toast";
import { createGuestOrder } from "../../../../api/orders";
import {
  getBillByNumber,
  getBusinessByTableCode,
  getMenuByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
} from "../../../../api/bills";
import GuestMenuPage from "./page";

const categories = [
  {
    name: "Food",
    items: [
      { id: "b", name: "Burger", price: 5, is_available: true },
      { id: "j", name: "Jamón", price: 5, is_available: true },
    ],
  },
];
const business = {
  id: 42,
  name: "Cafe",
  default_currency: "USD",
  display_currency: "USD",
  default_language: "en",
  kitchen_enabled: true,
  orders_enabled: true,
};
const offers = [{ id: 1, name: "Martes de café", is_active: true }];
const bundles = [
  {
    id: 7,
    name: "Combo ibérico",
    price: 9,
    is_active: true,
    items: [{ menu_item_id: "j", quantity: 1 }],
  },
];

beforeEach(() => {
  localStorage.clear();
  (getTableByCode as jest.Mock).mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business,
    menu: { categories: "[]" },
    categories,
  });
  (getBusinessByTableCode as jest.Mock).mockResolvedValue({ business });
  (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
  (getMenuByTableCode as jest.Mock).mockResolvedValue({
    categories,
    offers,
    bundles,
  });
});

const germanCategories = [
  {
    name: "Speisen",
    items: [
      { id: "b", name: "Hamburger", price: 5, is_available: true },
      { id: "j", name: "Schinken", price: 5, is_available: true },
    ],
  },
];
const table = { table_code: "T1", name: "Table 1", capacity: 2, is_active: true };

function cartWithBurger() {
  localStorage.setItem(
    "payverge_cart_T1",
    JSON.stringify({
      items: [
        { itemType: "menu_item", menuItemId: "b", name: "Burger", price: 5, quantity: 1 },
      ],
      timestamp: Date.now(),
      tableCode: "T1",
    }),
  );
}

beforeEach(() => {
  mockCart = null;
  mockQuote = null;
  mockLanguage = "de";
  jest.clearAllMocks();
  (getTableByCode as jest.Mock).mockImplementation(async (_code, language) => ({
    table,
    business,
    menu: { categories: "[]" },
    categories: language === "de" ? germanCategories : categories,
  }));
});

it("does not read the menu again when the table came in the guest's language", async () => {
  render(<GuestMenuPage />);
  await waitFor(() =>
    expect(screen.getByTestId("dishes").textContent).toBe("Hamburger,Schinken"),
  );
  expect(getTableByCode).toHaveBeenCalledTimes(1);
  expect(getTableByCode).toHaveBeenCalledWith("T1", "de");
  expect(getMenuByTableCode).not.toHaveBeenCalled();
});

it("shows cart lines in the guest's language and keeps the names it orders with", async () => {
  cartWithBurger();
  render(<GuestMenuPage />);
  await waitFor(() => expect(mockCart?.cart?.[0]?.name).toBe("Hamburger"));
  (createGuestOrder as jest.Mock).mockReturnValue(new Promise(() => {}));
  await act(async () => void mockCart.onSubmitOrder());
  // Only the guest writes notes; the kitchen shows the table by itself.
  expect((createGuestOrder as jest.Mock).mock.calls[0][1].notes).toBeUndefined();
  expect((createGuestOrder as jest.Mock).mock.calls[0][1].items[0]).toMatchObject({
    menu_item_id: "b",
    menu_item_name: "Burger",
  });
});

it("asks again when the order costs more than the button said", async () => {
  cartWithBurger();
  mockQuote = { total: 6.1, lines: [] };
  render(<GuestMenuPage />);
  await waitFor(() => expect(mockCart?.cart).toHaveLength(1));
  (createGuestOrder as jest.Mock).mockRejectedValue({
    response: {
      status: 409,
      data: { code: "price_changed", quote: { total: 9.9 } },
    },
  });
  await act(async () => mockCart.onSubmitOrder());
  expect((createGuestOrder as jest.Mock).mock.calls[0][1].expected_total).toBe(6.1);
  expect(mockRefreshQuote).toHaveBeenCalled();
  expect((toast as unknown as jest.Mock).mock.calls.flat().join()).toContain(
    "menu.orderErrorPriceChanged",
  );
  expect(mockCart.cart).toHaveLength(1);
  expect((toast as any).error).not.toHaveBeenCalled();
});

it("says that a paid bill was paid and links to it", async () => {
  (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
    bill: { id: 1, bill_number: "B1", status: "open" },
    items: [],
  });
  (getBillByNumber as jest.Mock).mockResolvedValue({ bill: { status: "paid" } });
  render(<GuestMenuPage />);
  await waitFor(() =>
    expect(screen.getByTestId("dishes")).toHaveTextContent("Hamburger"),
  );
  await act(async () => mockOnActiveBillChange(false));
  const [message] = (toast as unknown as jest.Mock).mock.calls.at(-1);
  const { container } = render(message({ id: "x" }));
  expect(container).toHaveTextContent("bill.billPaid");
  expect(container.querySelector("a")).toHaveAttribute("href", "/t/T1/bill");
});
