/** @jest-environment jsdom */
/** What the kitchen says offline and about orders whose bill has a payment. */
import React from "react";
import { act, render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    loading: false,
    hasAccess: true,
    isSuspended: false,
  }),
}));

jest.mock("@/api/kitchenOrders", () => ({
  getKitchenOrdersStatus: jest.fn(() =>
    Promise.resolve({ kitchen_enabled: true, orders_enabled: true }),
  ),
  toggleKitchenAndOrders: jest.fn(),
}));

jest.mock("@/api/orders", () => ({
  getOrders: jest.fn(() => Promise.resolve({ orders: [], total: 0 })),
  getAllActiveOrders: jest.fn(() =>
    Promise.resolve({
      items: [],
      metadata: { total: 0, pageSize: 100, pagesFetched: 0 },
      capped: false,
    }),
  ),
  updateOrderStatus: jest.fn(),
  cancelOrder: jest.fn().mockResolvedValue({}),
  getOrderStatusText: jest.fn((status: string) => status),
  parseOrderItems: (items: string) => JSON.parse(items || "[]"),
}));

jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => ({ retriesExhausted: false, reconnect: jest.fn() }),
}));

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({
    isWeb3User: true,
    isStaffUser: false,
    staffData: null,
    isLoading: false,
    isInitialized: true,
  }),
}));

let mockOnline = true;
jest.mock("@/contexts/ConnectivityContext", () => ({
  useConnectivity: () => ({ isOnline: mockOnline, since: null }),
}));
let mockStaff: Record<string, unknown> = {};
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
const mockToast = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: Object.assign((...a: unknown[]) => mockToast(...a), {
    success: jest.fn(),
    error: jest.fn(),
  }),
}));

import Kitchen from "@/components/business/Kitchen";
import { cancelOrder, type Order } from "@/api/orders";

const K = "businessDashboard.dashboard.kitchenManager.";
const makeOrder = (id: number, status: string, paid = 0) =>
  ({
    id,
    bill_id: 10,
    business_id: 1,
    order_number: `K-${id}`,
    status,
    items: "[]",
    currency: "USD",
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
    bill: { id: 10, paid_amount: paid },
  }) as unknown as Order;

const queryClient = new QueryClient();
const board = (orders: Order[], onOrderStatusChange: jest.Mock) => (
    <QueryClientProvider client={queryClient}>
      <Kitchen
        businessId={1}
        globalOrders={{ 10: orders }}
        globalOrdersLoaded
        kitchenEnabled
        kitchenStatusLoading={false}
        onKitchenStatusChange={jest.fn()}
        onOrderStatusChange={onOrderStatusChange}
      />
    </QueryClientProvider>
);
const renderKitchen = (orders: Order[], onOrderStatusChange = jest.fn()) =>
  render(board(orders, onOrderStatusChange));
const tab = (name: string) =>
  screen.findByRole("tab", { name: new RegExp(`tabs\\.${name}`) });

beforeEach(() => {
  jest.clearAllMocks();
  mockOnline = true;
  mockStaff = { isStaff: false, permissions: [] };
  jest.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => jest.restoreAllMocks());

it.each([
  [true, "live"],
  [false, "offline"],
])("says how current the board is (online: %s)", async (online, word) => {
  mockOnline = online;
  renderKitchen([makeOrder(1, "approved")]);
  expect(await screen.findByText(`${K}shell.${word}`)).toBeInTheDocument();
  expect(
    screen.queryByText(`${K}shell.${online ? "offline" : "live"}`),
  ).toBeNull();
});

it("goes back to the order when starting to cook was not saved", async () => {
  renderKitchen(
    [makeOrder(1, "approved")],
    jest.fn().mockRejectedValue(new Error("offline")),
  );
  fireEvent.click(await screen.findByText(`${K}buttons.startCooking`));
  await waitFor(async () =>
    expect(await tab("approved")).toHaveAttribute("aria-selected", "true"),
  );
  expect(screen.getByText("#K-1")).toBeInTheDocument();
  expect(screen.getByText(`${K}buttons.startCooking`)).toBeInTheDocument();
});

it("keeps the newer copy when a change was saved but its answer got lost", async () => {
  let fail: (error: Error) => void = () => {};
  const change = jest.fn(
    () => new Promise<void>((_, reject) => (fail = reject)),
  );
  const { rerender } = renderKitchen([makeOrder(1, "approved")], change);
  fireEvent.click(await screen.findByText(`${K}buttons.startCooking`));
  rerender(
    board(
      [{ ...makeOrder(1, "in_kitchen"), updated_at: "2099-01-01T00:00:00Z" }],
      change,
    ),
  );
  await act(async () => fail(new Error("timeout")));
  expect(screen.queryByText(`${K}buttons.startCooking`)).toBeNull();
  fireEvent.click(await tab("inKitchen"));
  expect(await screen.findByText("#K-1")).toBeInTheDocument();
});

it("counts past nine on the tabs", async () => {
  renderKitchen(
    Array.from({ length: 12 }, (_, i) => makeOrder(i + 1, "approved")),
  );
  expect(await tab("approved")).toHaveTextContent("12");
});

describe("cancelling when the bill has a payment", () => {
  const openDialog = async () => {
    fireEvent.click(await screen.findByText(`${K}cancelOrder`));
    return screen.findByRole("dialog");
  };

  it("says that no money goes back, and afterwards what is due", async () => {
    (cancelOrder as jest.Mock).mockResolvedValue({ refund_due: 12 });
    renderKitchen([makeOrder(1, "approved", 20)]);
    const dialog = await openDialog();
    expect(within(dialog).getByTestId("paid-cancel-notice")).toHaveTextContent(
      "billManager.cancelRefund.paid",
    );
    expect(within(dialog).queryByText(`${K}cancelWarning`)).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: /soldOut/ }));
    fireEvent.click(
      within(dialog).getByRole("button", { name: /cancelConfirm/ }),
    );
    await waitFor(() =>
      expect(mockToast).toHaveBeenCalledWith(
        "billManager.cancelRefund.due",
        // One message per bill, so that the newest total replaces the last one.
        expect.objectContaining({ id: "refund-due-10" }),
      ),
    );
  });

  it("sends a manager without the refund right to the owner", async () => {
    mockStaff = {
      isStaff: true,
      isManager: true,
      permissions: ["orders:status"],
    };
    renderKitchen([makeOrder(1, "approved", 20)]);
    expect(
      within(await openDialog()).getByTestId("paid-cancel-notice"),
    ).toHaveTextContent("billManager.cancelRefund.paidStaff");
  });

  it("keeps the usual words on an unpaid bill", async () => {
    renderKitchen([makeOrder(1, "approved")]);
    const dialog = await openDialog();
    expect(within(dialog).queryByTestId("paid-cancel-notice")).toBeNull();
    expect(within(dialog).getByText(`${K}cancelWarning`)).toBeInTheDocument();
  });

  it("does not offer it to a cook, whom the server refuses", async () => {
    mockStaff = {
      isStaff: true,
      permissions: ["orders:status", "orders:kitchen"],
    };
    renderKitchen([makeOrder(1, "approved", 20)]);
    await screen.findByText("#K-1");
    expect(screen.queryByText(`${K}cancelOrder`)).toBeNull();
  });
});
