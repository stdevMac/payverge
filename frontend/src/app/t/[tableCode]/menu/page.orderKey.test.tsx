/** @jest-environment jsdom */
import React from "react";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import toast from "react-hot-toast";

jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
}));

// Every lazy component renders as one "add beer" button when it is the menu.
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
            onAddToCart?.("Beer", 5, 1, undefined, undefined, {
              itemType: "menu_item",
              menuItemId: "beer",
            })
          }
        >
          add beer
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
  default: ({
    cart,
    orderLoading,
    onUpdateQuantity,
    onSubmitOrder,
  }: {
    cart: Array<{ quantity: number }>;
    orderLoading: boolean;
    onUpdateQuantity: (index: number, quantity: number) => void;
    onSubmitOrder: () => void;
  }) => (
    <div>
      <span data-testid="cart-lines">{cart.length}</span>
      <button type="button" onClick={() => onUpdateQuantity(0, 0)}>
        remove line
      </button>
      <button type="button" onClick={() => onUpdateQuantity(0, 2)}>
        two beers
      </button>
      <button type="button" disabled={orderLoading} onClick={onSubmitOrder}>
        place order
      </button>
    </div>
  ),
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
  guestBillRef: () => "bill-token",
  setBillFiscalCustomerByNumber: jest.fn(),
}));
jest.mock("../../../../api/orders", () => ({
  createGuestOrder: jest.fn(),
  getGuestOrdersByBillNumber: jest.fn().mockResolvedValue({ orders: [] }),
  parseOrderItems: () => [],
}));
jest.mock("@/hooks/useGuestBillSync", () => ({ useGuestBillSync: () => ({ connected: false }) }));
jest.mock("@/hooks/useOrderQuote", () => ({
  useOrderQuote: () => ({
    quote: null,
    isPending: false,
    error: null,
    isValid: true,
    blockedLines: [],
  }),
}));

import {
  getBusinessByTableCode,
  getMenuByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
} from "../../../../api/bills";
import {
  createGuestOrder,
  getGuestOrdersByBillNumber,
} from "../../../../api/orders";
import GuestMenuPage from "./page";

const categories = [
  {
    name: "Drinks",
    items: [{ id: "beer", name: "Beer", price: 5, is_available: true }],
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

const sentKeys = () =>
  (createGuestOrder as jest.Mock).mock.calls.map(
    (call) => call[2].idempotencyKey as string,
  );
const sentReplaces = () =>
  (createGuestOrder as jest.Mock).mock.calls.map(
    (call) => call[1].replaces_request_ids as string[] | undefined,
  );
const toasts = () =>
  [toast as unknown as jest.Mock, toast.error as jest.Mock].flatMap((mock) =>
    mock.mock.calls.map(([text]) => text as unknown),
  );
const expectCartLines = (count: number) =>
  waitFor(() =>
    expect(screen.getByTestId("cart-lines")).toHaveTextContent(String(count)),
  );
const storedCart = () => localStorage.getItem("payverge_cart_T1");

async function addBeer() {
  fireEvent.click(await screen.findByText("add beer"));
  await expectCartLines(1);
}

async function placeOrder() {
  const before = sentKeys().length;
  fireEvent.click(screen.getByText("place order"));
  await waitFor(() => expect(sentKeys()).toHaveLength(before + 1));
  await waitFor(() => expect(screen.getByText("place order")).toBeEnabled());
}

async function reload() {
  await waitFor(() => expect(storedCart()).toContain("Beer"));
  cleanup();
  (toast as unknown as jest.Mock).mockClear();
  render(<GuestMenuPage />);
  await screen.findByText("add beer");
  await expectCartLines(1);
}

/** Taps the Clear button of the "cart restored" toast. */
async function clearFromToast() {
  const content = (toast as unknown as jest.Mock).mock.calls
    .map((call) => call[0])
    .find((value) => typeof value === "function");
  render(content({ id: "restored" }));
  fireEvent.click(screen.getByText("common.clear"));
}

describe("order key when the response to an order is lost", () => {
  beforeEach(async () => {
    jest.clearAllMocks();
    localStorage.clear();
    jest.spyOn(console, "error").mockImplementation(() => {});
    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { table_code: "T1", name: "Table 1", capacity: 2, is_active: true },
      business,
      menu: { categories: "[]" },
      categories,
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({ business });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
    (getMenuByTableCode as jest.Mock).mockResolvedValue({ categories });
    (createGuestOrder as jest.Mock).mockRejectedValue(
      Object.assign(new Error("Network Error"), { code: "ERR_NETWORK" }),
    );

    render(<GuestMenuPage />);
    await addBeer();
    await placeOrder();
  });
  afterEach(() => jest.restoreAllMocks());

  it("retries the restored cart with the same key", async () => {
    await reload();
    await placeOrder();
    expect(sentKeys()[1]).toBe(sentKeys()[0]);
  });

  it("uses a new key after Clear on the restored-cart toast", async () => {
    await reload();
    await clearFromToast();
    await expectCartLines(0);
    await addBeer();
    await placeOrder();
    expect(sentKeys()[1]).not.toBe(sentKeys()[0]);
  });

  it("uses a new key after the last line is removed following a reload", async () => {
    await reload();
    fireEvent.click(screen.getByText("remove line"));
    await expectCartLines(0);
    await addBeer();
    await placeOrder();
    expect(sentKeys()[1]).not.toBe(sentKeys()[0]);
  });

  it("uses a new key after the last line is removed without a reload", async () => {
    fireEvent.click(screen.getByText("remove line"));
    await expectCartLines(0);
    await addBeer();
    await placeOrder();
    expect(sentKeys()[1]).not.toBe(sentKeys()[0]);
    // The first order may have arrived all the same.
    expect(sentReplaces()).toEqual([undefined, [sentKeys()[0]]]);
  });

  it("sends the first key along with a changed cart, also after a reload", async () => {
    fireEvent.click(screen.getByText("two beers"));
    await placeOrder();
    await reload();
    fireEvent.click(screen.getByText("add beer"));
    await placeOrder();
    const [first, second, third] = sentKeys();
    expect(new Set([first, second, third]).size).toBe(3);
    expect(sentReplaces()).toEqual([undefined, [first], [first, second]]);
  });

  it("tells the guest that the first order arrived and keeps the changed cart", async () => {
    const order = {
      id: 5,
      status: "pending",
      items: "[]",
      updated_at: new Date().toISOString(),
    };
    const bill = { id: 9, public_token: "bill-token", status: "open" };
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill });
    (getGuestOrdersByBillNumber as jest.Mock).mockResolvedValue({
      orders: [order],
    });
    fireEvent.click(screen.getByText("two beers"));
    (createGuestOrder as jest.Mock).mockRejectedValueOnce({
      status: 409,
      response: {
        status: 409,
        data: {
          code: "previous_order_placed",
          request_id: sentKeys()[0],
          bill,
          order,
        },
      },
    });
    await placeOrder();
    expect(toasts()).toContain("menu.orderEarlierPlaced");
    expect(await screen.findByTestId("guest-order-strip")).toBeInTheDocument();
    await expectCartLines(1);

    // They still want it: the answered key is not sent again.
    await placeOrder();
    expect(sentKeys()[2]).toBe(sentKeys()[1]);
    expect(sentReplaces()[2]).toBeUndefined();
  });

  it.each(["order_replaced", "idempotency_conflict"])(
    "takes a new key after %s",
    async (code) => {
      (createGuestOrder as jest.Mock).mockRejectedValueOnce({
        status: 409,
        response: { status: 409, data: { code } },
      });
      await placeOrder();
      expect(toasts()).toContain("menu.orderEarlierPlaced");
      await placeOrder();
      expect(sentKeys()[2]).not.toBe(sentKeys()[1]);
      expect(sentReplaces()[2]).toBeUndefined();
    },
  );
});

it.each([
  ["throws", () => { throw new DOMException("insecure", "SecurityError"); }],
  ["is null", () => null],
])("shows the menu and takes an order when browser storage %s", async (_name, get) => {
  const originals = (["localStorage", "sessionStorage"] as const).map(
    (key) => [key, Object.getOwnPropertyDescriptor(window, key)] as const,
  );
  for (const [key] of originals) {
    Object.defineProperty(window, key, { configurable: true, get });
  }
  jest.spyOn(console, "error").mockImplementation(() => {});
  (createGuestOrder as jest.Mock).mockClear();
  try {
    render(<GuestMenuPage />);
    await addBeer();
    await placeOrder();
    expect(createGuestOrder).toHaveBeenCalledTimes(1);
  } finally {
    cleanup();
    for (const [key, original] of originals) {
      if (original) Object.defineProperty(window, key, original);
    }
    jest.restoreAllMocks();
  }
});
