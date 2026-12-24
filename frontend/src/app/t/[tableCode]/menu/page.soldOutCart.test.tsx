/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
}));

// Every lazy component renders as one "add all" button when it is the menu.
jest.mock("next/dynamic", () => ({
  __esModule: true,
  default: () => {
    const MockDynamic = ({
      categories,
      onAddToCart,
    }: {
      categories?: unknown;
      onAddToCart?: (...args: unknown[]) => void;
    }) =>
      categories ? (
        <button
          type="button"
          onClick={() => {
            onAddToCart?.("Beer", 5, 1, undefined, undefined, {
              itemType: "menu_item",
              menuItemId: "beer",
            });
            onAddToCart?.("Soup", 7, 1, undefined, undefined, {
              itemType: "menu_item",
              menuItemId: "soup",
            });
            onAddToCart?.("Lunch combo", 9, 1, undefined, undefined, {
              itemType: "bundle",
              bundleId: 7,
            });
          }}
        >
          add all
        </button>
      ) : null;
    return MockDynamic;
  },
}));

jest.mock("react-hot-toast", () => {
  const mock = Object.assign(jest.fn(), {
    success: jest.fn(),
    error: jest.fn(),
    dismiss: jest.fn(),
  });
  return { __esModule: true, default: mock };
});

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
jest.mock("./_components/OrderSuccessModal", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("./_components/CartModal", () => ({
  __esModule: true,
  default: ({
    cart,
    unavailableLines,
    quoteBlocked,
    quoteBlockedMessage,
    quoteError,
  }: {
    cart: Array<{ name: string }>;
    unavailableLines: number[];
    quoteBlocked: boolean;
    quoteBlockedMessage: string;
    quoteError: unknown;
  }) => (
    <div>
      <span data-testid="cart">{cart.map((l) => l.name).join(",")}</span>
      <span data-testid="marked">
        {unavailableLines.map((i) => cart[i].name).join(",")}
      </span>
      <span data-testid="message">
        {quoteError ? "quote failed" : quoteBlocked ? quoteBlockedMessage : ""}
      </span>
    </div>
  ),
}));

const mockT = (key: string, params?: { name?: string }) =>
  params?.name ? `${key}:${params.name}` : key;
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
  quoteGuestOrder: jest.fn(),
}));
jest.mock("@/hooks/useGuestBillSync", () => ({ useGuestBillSync: jest.fn() }));

import {
  getBusinessByTableCode,
  getMenuByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
} from "../../../../api/bills";
import { quoteGuestOrder } from "../../../../api/orders";
import GuestMenuPage from "./page";

const categories = [
  {
    name: "Drinks",
    items: [
      { id: "beer", name: "Beer", price: 5, is_available: true },
      { id: "soup", name: "Soup", price: 7, is_available: true },
      { id: "cake", name: "Cake", price: 4, is_available: true },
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

const bundles = [
  {
    id: 7,
    name: "Lunch combo",
    price: 9,
    is_active: true,
    items: [{ menu_item_id: "cake", quantity: 1 }],
  },
];
// What the quote endpoint answers for a cart with blocked dishes, as the axios
// layer rethrows it. It never answers 200 with an unorderable line.
const refusal = (items: Array<{ menu_item_id: string; reason: string }>) =>
  Object.assign(new Error("One or more items are unavailable"), {
    status: 409,
    response: {
      status: 409,
      data: {
        code: "item_not_orderable",
        error: "One or more items are unavailable",
        message: "One or more items are unavailable",
        details: { items },
      },
    },
  });

async function renderCartWith(
  items: Array<{ menu_item_id: string; reason: string }>,
) {
  (quoteGuestOrder as jest.Mock).mockRejectedValue(refusal(items));
  render(<GuestMenuPage />);
  fireEvent.click(await screen.findByText("add all"));
  await waitFor(() =>
    expect(screen.getByTestId("cart")).toHaveTextContent(
      "Beer,Soup,Lunch combo",
    ),
  );
}

describe("cart blocked by a dish that sold out", () => {
  beforeEach(() => {
    localStorage.clear();
    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
      business,
      menu: { categories: "[]" },
      categories,
      bundles,
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({ business });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
    (getMenuByTableCode as jest.Mock).mockResolvedValue({ categories, bundles });
  });

  it.each([
    ["soup", "inventory_out", "Soup"],
    ["soup", "manual_disabled", "Soup"],
    ["cake", "inventory_out", "Lunch combo"],
  ])("marks and names the line for %s (%s)", async (id, reason, name) => {
    await renderCartWith([{ menu_item_id: id, reason }]);
    await waitFor(() =>
      expect(screen.getByTestId("marked").textContent).toBe(name),
    );
    expect(screen.getByTestId("message").textContent).toBe(
      `menu.orderErrorItemUnavailable:${name}`,
    );
  });

  it.each([
    ["soup", "Soup"],
    ["cake", "Lunch combo"],
  ])("names the line of which there is not enough (%s)", async (id, name) => {
    await renderCartWith([{ menu_item_id: id, reason: "insufficient_stock" }]);
    await waitFor(() =>
      expect(screen.getByTestId("message").textContent).toBe(
        `menu.orderErrorInsufficientStockNamed:${name}`,
      ),
    );
    // Fewer can still be ordered, so nothing has to be removed.
    expect(screen.getByTestId("marked").textContent).toBe("");
  });

  it("marks nothing when the venue is closed", async () => {
    await renderCartWith([
      { menu_item_id: "beer", reason: "business_closed" },
      { menu_item_id: "soup", reason: "business_closed" },
    ]);
    await waitFor(() =>
      expect(screen.getByTestId("message").textContent).toBe(
        "menu.businessClosed",
      ),
    );
    expect(screen.getByTestId("marked").textContent).toBe("");
  });
});
