/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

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
jest.mock("./_components/CartModal", () => ({
  __esModule: true,
  default: () => null,
}));

const mockT = (key: string) => key;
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
jest.mock("@/hooks/useOrderQuote", () => ({
  useOrderQuote: () => ({
    quote: null,
    isPending: false,
    error: null,
    isValid: true,
    blockedLines: [],
  }),
}));

import toast from "react-hot-toast";
import { getGuestOrdersByBillNumber } from "../../../../api/orders";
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
    offers,
    bundles,
  });
  (getBusinessByTableCode as jest.Mock).mockResolvedValue({ business });
  (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
  (getMenuByTableCode as jest.Mock).mockResolvedValue({
    categories,
    offers,
    bundles,
  });
});

async function search(text: string) {
  render(<GuestMenuPage />);
  await waitFor(() =>
    expect(screen.getByTestId("dishes")).toHaveTextContent("Burger,Jamón"),
  );
  fireEvent.change(screen.getByLabelText("menu.search.placeholder"), {
    target: { value: text },
  });
}

it.each([
  ["Burger ", "Burger"],
  ["jamon", "Jamón"],
])("finds the dish for the search %j", async (text, dish) => {
  await search(text);
  await waitFor(() =>
    expect(screen.getByTestId("dishes").textContent).toBe(dish),
  );
});

it("finds offers and bundles without accents", async () => {
  await search("cafe ");
  expect(await screen.findByText("Martes de café")).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("menu.search.placeholder"), {
    target: { value: "iberico" },
  });
  expect(await screen.findByText("Combo ibérico")).toBeInTheDocument();
});

it("shows the whole menu for a search of only spaces", async () => {
  await search("  ");
  expect(screen.getByTestId("dishes").textContent).toBe("Burger,Jamón");
});

it("hides search and filters while the menu has no dishes", async () => {
  const empty = [{ name: "Food", items: [] }];
  (getTableByCode as jest.Mock).mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business,
    menu: { categories: "[]" },
    categories: empty,
  });
  (getMenuByTableCode as jest.Mock).mockResolvedValue({
    categories: empty,
    offers: [],
    bundles: [],
  });
  render(<GuestMenuPage />);
  expect(await screen.findByTestId("guest-menu-chrome")).toBeInTheDocument();
  expect(screen.queryByRole("searchbox")).toBeNull();
  expect(screen.queryByRole("button", { name: "menu.filters.title" })).toBeNull();
});

it("leaves out categories without dishes", async () => {
  const withEmpty = [...categories, { name: "Desserts", items: [] }];
  (getTableByCode as jest.Mock).mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business,
    menu: { categories: "[]" },
    categories: withEmpty,
  });
  render(<GuestMenuPage />);
  await waitFor(() =>
    expect(screen.getByTestId("dishes")).toHaveTextContent("Burger,Jamón"),
  );
  expect(screen.getByTestId("dishes")).toHaveAttribute("data-sections", "1");
});

const closedLine = { id: 5, status: "cancelled", cancel_reason: "bill_closed" };
const guestCancelled = { id: 5, status: "cancelled", cancelled_by_guest: true };
const refused = { id: 5, status: "cancelled", cancel_reason: "No bread left" };

it.each([
  ["voided after the guest cancelled", "voided", guestCancelled, ["orders.cancelled"]],
  ["cleared by staff", "voided", closedLine, ["bill.billClosedMessage"]],
  // The strip tells this one, with the reason.
  ["voided by a refused order", "voided", refused, []],
  ["closed", "closed", closedLine, ["bill.billClosedMessage"]],
])("tells the truth about a bill %s", async (_case, status, order, messages) => {
  (getGuestOrdersByBillNumber as jest.Mock).mockResolvedValue({
    orders: [order],
    total: 1,
  });
  (toast as unknown as jest.Mock).mockClear();
  (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
    bill: { id: 1, bill_number: "B1", status: "open" },
    items: [],
  });
  (getBillByNumber as jest.Mock).mockResolvedValue({ bill: { status } });
  render(<GuestMenuPage />);
  await waitFor(() =>
    expect(screen.getByTestId("dishes")).toHaveTextContent("Burger"),
  );
  await act(async () => mockOnActiveBillChange(false));
  expect((toast as unknown as jest.Mock).mock.calls.map(([text]) => text)).toEqual(
    messages,
  );
});
