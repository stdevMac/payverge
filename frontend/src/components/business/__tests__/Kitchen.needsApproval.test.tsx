/** @jest-environment jsdom */
/**
 * Kitchen used to filter to approved+ orders, so a kitchen-tab-only operator
 * never saw brand-new (pending) orders until someone approved them from Bills.
 * The board now splits pending orders into a "Needs approval" strip with an
 * in-place approve action that reuses the shared status-change callback.
 */
import React from "react";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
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

import Kitchen from "@/components/business/Kitchen";
import { cancelOrder, type Order } from "@/api/orders";

const pendingOrder: Order = {
  id: 7,
  bill_id: 10,
  business_id: 1,
  order_number: "K-7",
  status: "pending",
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

function renderKitchen(
  onOrderStatusChange = jest.fn(),
  orders: Order[] = [pendingOrder],
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <Kitchen
        businessId={1}
        globalOrders={{ 10: orders }}
        globalOrdersLoaded
        kitchenEnabled
        kitchenStatusLoading={false}
        onKitchenStatusChange={jest.fn()}
        onOrderStatusChange={onOrderStatusChange}
      />
    </QueryClientProvider>,
  );
  return onOrderStatusChange;
}

const APPROVE_BTN =
  "businessDashboard.dashboard.kitchenManager.needsApproval.approve";

it("surfaces a pending order in the Needs-approval strip with a count badge", async () => {
  renderKitchen();
  await waitFor(() =>
    expect(screen.getByTestId("needs-approval-count")).toHaveTextContent("1"),
  );
  expect(screen.getByText(/#K-7/)).toBeInTheDocument();
});

// PV-LIVE-20260720-002: order number must not glue to the items count
// (e.g. "#K-71 items" when count is 1).
it("separates order number from items count in the needs-approval title", async () => {
  renderKitchen();
  await waitFor(() =>
    expect(screen.getByTestId("needs-approval-title-7")).toBeInTheDocument(),
  );
  const title = screen.getByTestId("needs-approval-title-7");
  const text = title.textContent || "";
  // Glue bug was "#K-71 items" when count=1 sat against the order id.
  expect(text).not.toMatch(/#K-71/);
  expect(text).toMatch(/#K-7/);
  expect(text).toContain("·");
});

it("says which table ordered what, with options, prices and requests", async () => {
  renderKitchen(jest.fn(), [
    {
      ...pendingOrder,
      notes: "Table 1 - Initial Order",
      bill: { id: 10, table_id: 36, table: { name: "Table 1" } },
      items: JSON.stringify([
        {
          id: "i1",
          menu_item_name: "Burger",
          quantity: 2,
          price: 12,
          options: [
            { id: "o1", name: "Bacon", price_change: 2, is_required: false },
            { id: "o2", name: "Rare", price_change: 0, is_required: true },
          ],
          special_requests: "no onions",
          subtotal: 28,
        },
      ]),
    } as unknown as Order,
  ]);
  const banner = await screen.findByTestId("needs-approval-banner");
  const title = within(banner).getByTestId("needs-approval-title-7");
  // The label is the mocked translation key; the seed name is localized to it.
  expect(title).toHaveTextContent("billManager.table 1");
  expect(title).not.toHaveTextContent("K-7");
  expect(within(banner).getByText("#K-7")).toBeInTheDocument();
  expect(banner).toHaveTextContent("2×Burger+ Bacon (+$2.00)+ Rare\"no onions\"");
  expect(banner).not.toHaveTextContent(/Initial Order|initialOrder/);
});

it("keeps a note the guest typed", async () => {
  renderKitchen(jest.fn(), [
    {
      ...pendingOrder,
      notes: "Birthday, please bring a candle",
      bill: { id: 10, table_id: 36, table: { name: "Table 1" } },
    } as unknown as Order,
  ]);
  expect(
    await screen.findByText("Birthday, please bring a candle"),
  ).toBeInTheDocument();
});

it("approves a pending order via the shared status-change callback", async () => {
  const onOrderStatusChange = jest.fn().mockResolvedValue(undefined);
  renderKitchen(onOrderStatusChange);

  const approveBtn = await screen.findByRole("button", { name: APPROVE_BTN });
  fireEvent.click(approveBtn);

  await waitFor(() =>
    expect(onOrderStatusChange).toHaveBeenCalledWith(7, "approved", "kitchen"),
  );
  // Optimistically leaves the strip once approved.
  await waitFor(() =>
    expect(screen.queryByTestId("needs-approval-count")).not.toBeInTheDocument(),
  );
});

it.each([
  [60_000, "billManager.pendingOrders.awaitingPayment"],
  [-60_000, "billManager.pendingOrders.expired"],
])(
  "does not offer Approve on a delivery order accepted before payment (%s ms)",
  async (expiresIn, label) => {
    renderKitchen(jest.fn(), [
      pendingOrder,
      {
        ...pendingOrder,
        id: 8,
        order_number: "K-8",
        delivery: {
          delivery_id: 1,
          delivery_number: "D-1",
          delivery_status: "confirmed",
          customer_name: "",
          customer_phone: "",
          street: "",
          city: "",
          payment_expires_at: new Date(Date.now() + expiresIn).toISOString(),
        },
      },
    ]);
    expect(await screen.findByTestId("needs-approval-count")).toHaveTextContent(
      "1",
    );
    expect(screen.queryByTestId("needs-approval-title-8")).toBeNull();

    fireEvent.click(
      screen.getByText("businessDashboard.dashboard.kitchenManager.tabs.allOrders"),
    );
    expect(await screen.findByText(label)).toBeInTheDocument();
    // The strip and the card of the order that does need approval.
    expect(screen.getAllByRole("button", { name: APPROVE_BTN })).toHaveLength(2);
  },
);

it("can cancel an order that waits for approval", async () => {
  renderKitchen();
  fireEvent.click(
    await screen.findByRole("button", {
      name: "businessDashboard.dashboard.kitchenManager.cancelOrder",
    }),
  );
  const dialog = await screen.findByRole("dialog");
  // One tap says why; typing is only for "other".
  expect(within(dialog).queryByRole("textbox")).toBeNull();
  fireEvent.click(
    within(dialog).getByRole("button", { name: /cancelReasons.soldOut/ }),
  );
  fireEvent.click(
    within(dialog).getByRole("button", { name: /cancelConfirm/ }),
  );
  await waitFor(() =>
    expect(cancelOrder).toHaveBeenCalledWith(
      1,
      7,
      "businessDashboard.dashboard.kitchenManager.cancelReasons.soldOut",
      undefined,
    ),
  );
  // Nobody can approve it after that, also before the next refresh.
  await waitFor(() =>
    expect(screen.queryByTestId("needs-approval-banner")).toBeNull(),
  );
});

it("shows every dish and the whole note on a board ticket", async () => {
  const names = ["Soup", "Steak", "Pasta", "Salad", "Flan"];
  const note = `No nuts anywhere, ${"please ".repeat(12)}thank you`;
  renderKitchen(jest.fn(), [
    {
      ...pendingOrder,
      status: "approved",
      notes: note,
      items: JSON.stringify(
        names.map((name, i) => ({
          id: `i${i}`,
          menu_item_name: name,
          quantity: 1,
          price: 1,
          options: [],
          special_requests: "",
          subtotal: 1,
        })),
      ),
    } as Order,
  ]);
  for (const name of names) {
    expect(await screen.findByText(name)).toBeInTheDocument();
  }
  expect(screen.getByText(note)).toBeInTheDocument();
});
