/** @jest-environment jsdom */
/**
 * K-11: the backend allows cancelling in_kitchen orders; the list view only
 * offered Cancel on approved/ready. KDS stays action-minimal by design.
 */
import React from "react";
import {
  act,
  render,
  screen,
  fireEvent,
  waitFor,
  within,
} from "@testing-library/react";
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
  cancelOrder: jest.fn(),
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

let mockStaffContext: Record<string, unknown> = {
  isStaff: false,
  permissions: [],
};
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaffContext,
}));

import { ManagerPinProvider } from "@/components/business/managerPin";
import Kitchen from "@/components/business/Kitchen";
import { cancelOrder, type Order } from "@/api/orders";

const inKitchenOrder: Order = {
  id: 3,
  bill_id: 10,
  business_id: 1,
  order_number: "K-3",
  status: "in_kitchen",
  items: JSON.stringify([
    {
      id: "i1",
      menu_item_name: "Soup",
      quantity: 1,
      price: 12,
      options: [],
      special_requests: "",
      subtotal: 12,
    },
  ]),
  currency: "USD",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
} as Order;

const renderInKitchen = async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <ManagerPinProvider>
        <Kitchen
          businessId={1}
          globalOrders={{ 10: [inKitchenOrder] }}
          globalOrdersLoaded
          kitchenEnabled
          kitchenStatusLoading={false}
          onKitchenStatusChange={jest.fn()}
          onOrderStatusChange={jest.fn()}
        />
      </ManagerPinProvider>
    </QueryClientProvider>,
  );

  const inKitchenTab = await screen.findByRole("tab", {
    name: "businessDashboard.dashboard.kitchenManager.tabs.inKitchen",
  });
  fireEvent.click(inKitchenTab);

  await waitFor(() => expect(screen.getByText("#K-3")).toBeInTheDocument());
};

const cancelButton = () =>
  screen.queryByRole("button", {
    name: "businessDashboard.dashboard.kitchenManager.cancelOrder",
  });

describe("who may cancel an order that is being cooked", () => {
  afterEach(() => {
    mockStaffContext = { isStaff: false, permissions: [] };
  });

  it("does not offer it to a waiter, whom the server refuses", async () => {
    mockStaffContext = {
      isStaff: true,
      permissions: ["orders:status", "orders:write", "bills:payment"],
    };
    await renderInKitchen();
    expect(cancelButton()).toBeNull();
  });

  it.each([
    ["a manager", { isManager: true, permissions: ["orders:status"] }],
    ["a cook", { permissions: ["orders:status", "orders:kitchen"] }],
  ])("offers it to %s", async (_who, context) => {
    mockStaffContext = { isStaff: true, ...context };
    await renderInKitchen();
    expect(cancelButton()).toBeInTheDocument();
  });
});

it("offers Cancel on an in_kitchen order in list view", async () => {
  await renderInKitchen();
  const cancel = screen.getByText(
    "businessDashboard.dashboard.kitchenManager.cancelOrder",
  );
  expect(cancel).toBeInTheDocument();

  // The phone's Back button closes the question and stays on the board.
  fireEvent.click(cancel);
  expect(await screen.findByRole("dialog")).toBeInTheDocument();
  act(() => {
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.getByText("#K-3")).toBeInTheDocument();
});

it("asks a manager for the PIN and cancels with it", async () => {
  (cancelOrder as jest.Mock)
    .mockRejectedValueOnce(
      Object.assign(new Error("403"), {
        response: { status: 403, data: { code: "pin_required" } },
      }),
    )
    .mockResolvedValue({});
  await renderInKitchen();
  fireEvent.click(cancelButton()!);
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(
    within(dialog).getByRole("button", { name: /cancelReasons.soldOut/ }),
  );
  fireEvent.click(
    within(dialog).getByRole("button", { name: /cancelConfirm/ }),
  );
  await screen.findByText("managerPin.title");
  for (const key of ["4", "8", "2", "9", "Enter"]) {
    fireEvent.keyDown(window, { key });
  }
  await waitFor(() =>
    expect(cancelOrder).toHaveBeenLastCalledWith(
      1,
      3,
      expect.any(String),
      "4829",
    ),
  );
});
