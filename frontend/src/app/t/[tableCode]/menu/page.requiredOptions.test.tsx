/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
}));

let mockChatAdd: (...args: unknown[]) => unknown;
// The menu shows which dish it was told to open; the chat hands out its callback.
jest.mock("next/dynamic", () => ({
  __esModule: true,
  default: () => {
    const MockDynamic = ({
      categories,
      menuData,
      onAddToCart,
      dishToOpen,
      onDishClosed,
    }: {
      categories?: unknown;
      menuData?: unknown;
      onAddToCart?: (...args: unknown[]) => unknown;
      dishToOpen?: { item: { name: string }; quantity: number; note?: string };
      onDishClosed?: () => void;
    }) => {
      if (menuData && onAddToCart) mockChatAdd = onAddToCart;
      if (!categories) return null;
      return (
        <button type="button" data-testid="open-dish" onClick={onDishClosed}>
          {dishToOpen
            ? `${dishToOpen.item.name} x${dishToOpen.quantity} ${dishToOpen.note}`
            : "none"}
        </button>
      );
    };
    return MockDynamic;
  },
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: Object.assign(jest.fn(), {
    success: jest.fn(),
    error: jest.fn(),
    dismiss: jest.fn(),
  }),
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
jest.mock("./_components/CartModal", () => ({
  __esModule: true,
  default: ({ cart }: { cart: Array<{ name: string }> }) => (
    <span data-testid="cart">{cart.map((line) => line.name).join(",")}</span>
  ),
}));

const mockT = (key: string, params?: Record<string, unknown>) =>
  params?.options ? `${key}:${params.options}` : key;
const mockSetBusinessId = jest.fn();
jest.mock("../../../../i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: mockT,
    currentLanguage: "en",
    setBusinessId: mockSetBusinessId,
  }),
}));
jest.mock("../../../../api/bills", () => ({
  getTableByCode: jest.fn(),
  getOpenBillByTableCode: jest.fn(),
  getBusinessByTableCode: jest.fn(),
  getMenuByTableCode: jest.fn(),
  guestBillRef: () => "bill-token",
  setBillFiscalCustomerByNumber: jest.fn(),
}));
jest.mock("../../../../api/orders", () => ({
  createGuestOrder: jest.fn(),
  quoteGuestOrder: jest.fn().mockResolvedValue({}),
}));
jest.mock("@/hooks/useGuestBillSync", () => ({
  useGuestBillSync: () => ({ connected: false }),
}));

import toast from "react-hot-toast";
import {
  getBusinessByTableCode,
  getMenuByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
} from "../../../../api/bills";
import { stagePendingCartNavigation } from "@/components/guest/GuestTableView";
import GuestMenuPage from "./page";

const BURGER = "33333333-3333-4333-8333-333333333333";
const required = [
  { id: "point", name: "Cooking point", price_change: 0, is_required: true },
];
const categories = [
  {
    name: "Mains",
    items: [
      { id: BURGER, name: "Burger", price: 12, is_available: true, options: required },
      { id: "gone", name: "Gone", price: 9, is_available: false, options: required },
      { id: "coke", name: "Coke", price: 3, is_available: true },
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
  ai_available: true,
};

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  sessionStorage.clear();
  (getTableByCode as jest.Mock).mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business,
    menu: { categories: "[]" },
    categories,
    bundles: [],
  });
  (getBusinessByTableCode as jest.Mock).mockResolvedValue({ business });
  (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
  (getMenuByTableCode as jest.Mock).mockResolvedValue({ categories, bundles: [] });
});

const chatAdd = (id: string, name: string, quantity = 1, notes = "") => {
  let outcome: unknown;
  act(() => {
    outcome = mockChatAdd(name, 12, quantity, notes, {
      itemType: "menu_item",
      menuItemId: id,
    });
  });
  return outcome;
};

it("opens the dish the chat cannot finish, with quantity and note", async () => {
  render(<GuestMenuPage />);
  expect(await screen.findByTestId("open-dish")).toHaveTextContent("none");

  expect(chatAdd(BURGER, "Burger", 2, "no onion")).toEqual({
    needsChoice: "Burger. menu.chooseRequired:Cooking point",
  });
  expect(screen.getByTestId("open-dish")).toHaveTextContent("Burger x2 no onion");
  expect(toast.error).not.toHaveBeenCalled();
  fireEvent.click(screen.getByTestId("open-dish"));
  expect(screen.getByTestId("open-dish")).toHaveTextContent("none");

  // Everything else goes the usual way, with its own reason when refused.
  expect(chatAdd("gone", "Gone")).toBe("rejected");
  expect(toast.error).toHaveBeenCalledWith("menu.orderErrorItemUnavailable");
  expect(chatAdd("coke", "Coke")).toBe("applied");
  expect(screen.getByTestId("open-dish")).toHaveTextContent("none");
  expect(screen.getByTestId("cart")).toHaveTextContent("Coke");
});

it("opens a dish carried over from the table page", async () => {
  const ids = [
    "11111111-1111-4111-8111-111111111111",
    "22222222-2222-4222-8222-222222222222",
  ];
  expect(
    stagePendingCartNavigation(
      {
        tableCode: "T1",
        quantity: 3,
        notes: "well done",
        metadata: { itemType: "menu_item", menuItemId: BURGER },
        navigate: jest.fn(),
      },
      { storage: sessionStorage, randomUUID: () => ids.shift() ?? "" },
    ),
  ).toBe("deferred");
  render(<GuestMenuPage />);
  await waitFor(() =>
    expect(screen.getByTestId("open-dish")).toHaveTextContent(
      "Burger x3 well done",
    ),
  );
  expect(screen.getByTestId("cart")).toBeEmptyDOMElement();
  expect(toast.error).not.toHaveBeenCalled();
});
