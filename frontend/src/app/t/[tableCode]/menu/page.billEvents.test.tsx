/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
}));

// Every lazy component renders as one "add" button when it is the menu.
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
          onClick={() =>
            onAddToCart?.("Soup", 7, 1, undefined, undefined, {
              itemType: "menu_item",
              menuItemId: "soup",
            })
          }
        >
          add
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
jest.mock("./_components/CartModal", () => ({
  __esModule: true,
  default: ({ cart }: { cart: Array<{ name: string }> }) => (
    <span data-testid="cart">{cart.map((line) => line.name).join(",")}</span>
  ),
}));

const mockT = (key: string, params?: { names?: string }) =>
  params?.names ? `${key}:${params.names}` : key;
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
  getGuestOrdersByBillNumber: jest.fn().mockResolvedValue({ orders: [] }),
  parseOrderItems: () => [],
  quoteGuestOrder: jest.fn().mockResolvedValue({ lines: [] }),
}));

let sync: {
  billToken?: string;
  onActiveBillChange: (active: boolean) => void;
  onBillEvent: () => void;
};
jest.mock("@/hooks/useGuestBillSync", () => ({
  useGuestBillSync: (options: typeof sync) => {
    sync = options;
    return { connected: true };
  },
}));

import toast from "react-hot-toast";
import {
  getBillByNumber,
  getBusinessByTableCode,
  getMenuByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
} from "../../../../api/bills";
import GuestMenuPage from "./page";

const categories = [
  { name: "Food", items: [{ id: "soup", name: "Soup", price: 7, is_available: true }] },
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
const openBill = {
  bill: {
    id: 9,
    bill_number: "B-9",
    public_token: "bill-token",
    status: "open",
    total_amount: 7,
    paid_amount: 0,
  },
  items: [],
};

const calls = (mock: unknown) => (mock as jest.Mock).mock.calls.length;
const settle = () => act(async () => void (await new Promise((r) => setTimeout(r, 0))));

beforeEach(async () => {
  jest.clearAllMocks();
  localStorage.clear();
  (getTableByCode as jest.Mock).mockResolvedValue({
    table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
    business,
    menu: { categories: "[]" },
    categories,
    bundles: [],
  });
  (getBusinessByTableCode as jest.Mock).mockResolvedValue({ business });
  (getOpenBillByTableCode as jest.Mock).mockResolvedValue(openBill);
  (getMenuByTableCode as jest.Mock).mockResolvedValue({ categories, bundles: [] });
  render(<GuestMenuPage />);
  await screen.findByText("add");
  await settle();
});

it("reads the bill once and nothing else when a bill event arrives", async () => {
  const before = [
    calls(getTableByCode),
    calls(getMenuByTableCode),
    calls(getBusinessByTableCode),
    calls(getOpenBillByTableCode),
  ];
  // An event that opens a bill calls both handlers.
  act(() => {
    sync.onActiveBillChange(true);
    sync.onBillEvent();
  });
  await settle();
  expect([
    calls(getTableByCode),
    calls(getMenuByTableCode),
    calls(getBusinessByTableCode),
    calls(getOpenBillByTableCode),
  ]).toEqual([before[0], before[1], before[2], before[3] + 1]);
});

it("names the dishes that were not sent when the bill is paid", async () => {
  (getBillByNumber as jest.Mock).mockResolvedValue({ bill: { status: "paid" } });
  fireEvent.click(screen.getByText("add"));
  await waitFor(() => expect(screen.getByTestId("cart")).toHaveTextContent("Soup"));

  act(() => sync.onActiveBillChange(false));
  await waitFor(() => expect(screen.getByTestId("cart")).toHaveTextContent(""));
  expect(toast).toHaveBeenCalledWith(
    "menu.cartNotOrdered:\u2068Soup\u2069",
    expect.objectContaining({ duration: 10000 }),
  );
});

it("says nothing about dishes when the cart was empty", async () => {
  (getBillByNumber as jest.Mock).mockResolvedValue({ bill: { status: "paid" } });
  act(() => sync.onActiveBillChange(false));
  await waitFor(() => expect(toast).toHaveBeenCalled());
  expect(
    (toast as unknown as jest.Mock).mock.calls.some(([text]) =>
      String(text).startsWith("menu.cartNotOrdered"),
    ),
  ).toBe(false);
});

it("keeps the newer bill when an older read answers last", async () => {
  (getBillByNumber as jest.Mock).mockResolvedValue({ bill: { status: "paid" } });
  const answers: Array<(value: unknown) => void> = [];
  (getOpenBillByTableCode as jest.Mock).mockImplementation(
    () => new Promise((resolve) => answers.push(resolve)),
  );
  act(() => sync.onBillEvent());
  await settle();
  act(() => sync.onBillEvent());
  await settle();
  const read = (token: string) => ({
    ...openBill,
    bill: { ...openBill.bill, public_token: token },
  });
  await act(async () => answers[1](read("newer")));
  await act(async () => answers[0](read("older")));
  expect(sync.billToken).toBe("newer");
});
