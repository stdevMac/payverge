/** @jest-environment jsdom */
/**
 * K-1 regression: KitchenDisplayMode must stay mounted across a simulated
 * dashboard poll tick that delivers a NEW empty globalOrders reference. The
 * old code re-ran loadOrders(true) on every parent reference change, fell
 * into the API fallback (empty map), flipped `loading`, swapped in the
 * skeleton, and unmounted the KDS — dropping fullscreen on real tablets.
 */
import React from "react";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const translations: Record<string, string> = {
  "kitchenDisplay.launch": "Launch KDS Mode",
  "kitchenDisplay.title": "Kitchen Display System",
  "kitchenDisplay.liveUpdates": "Live Updates",
  "kitchenDisplay.lastUpdated": "Last updated {time}",
  "common.retry": "Retry",
  "businessDashboard.connectivity.offline": "You're offline.",
  "businessDashboard.dashboard.kitchenManager.warnings.realtimeDisconnected":
    "Real-time updates disconnected.",
  "businessDashboard.dashboard.kitchenManager.warnings.staleData":
    "The numbers shown may be out of date",
  "businessDashboard.dashboard.kitchenManager.warnings.kitchenOrdersCapped":
    "Showing the oldest live orders first.",
};

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => translations[key] ?? key,
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    loading: false,
    hasAccess: true,
    isSuspended: false,
  }),
}));

let mockIsOnline = true;
jest.mock("@/contexts/ConnectivityContext", () => ({
  useConnectivity: () => ({ isOnline: mockIsOnline, since: null }),
}));

jest.mock("@/api/kitchenOrders", () => ({
  getKitchenOrdersStatus: jest.fn(() =>
    Promise.resolve({ kitchen_enabled: true, orders_enabled: true }),
  ),
  toggleKitchenAndOrders: jest.fn(),
}));

const mockGetAllActiveOrders = jest.fn(() =>
  Promise.resolve({
    items: [],
    metadata: { total: 0, pageSize: 100, pagesFetched: 0 },
    capped: false,
  }),
);
jest.mock("@/api/orders", () => ({
  getOrders: jest.fn(() => Promise.resolve({ orders: [], total: 0 })),
  getAllActiveOrders: (...a: unknown[]) =>
    mockGetAllActiveOrders(...(a as [])),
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

jest.mock(
  "@/components/business/operational-alerts/EnableAlertSoundButton",
  () => ({ __esModule: true, default: () => null }),
);
jest.mock(
  "@/components/business/operational-alerts/OperationalAlertClaimStatus",
  () => ({ __esModule: true, default: () => null }),
);

import Kitchen from "@/components/business/Kitchen";
import type { Order } from "@/api/orders";

it("keeps KitchenDisplayMode mounted across a poll tick delivering a new empty orders map", async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const baseProps = {
    businessId: 1,
    globalOrdersCapped: false,
    kitchenEnabled: true,
    kitchenStatusLoading: false,
    onKitchenStatusChange: jest.fn(),
    onOrderStatusChange: jest.fn(),
  };
  const tree = (orders: Record<number, Order[]>) => (
    <QueryClientProvider client={client}>
      <Kitchen {...baseProps} globalOrders={orders} globalOrdersLoaded />
    </QueryClientProvider>
  );

  const { rerender } = render(tree({}));

  const launchButtons = await screen.findAllByText("Launch KDS Mode");
  fireEvent.click(launchButtons[0]);
  await waitFor(() =>
    expect(screen.getByText("Kitchen Display System")).toBeInTheDocument(),
  );

  rerender(tree({}));

  expect(screen.getByText("Kitchen Display System")).toBeInTheDocument();

  expect(mockGetAllActiveOrders).not.toHaveBeenCalled();
});

it("says on the full-screen display when the board may be out of date", async () => {
  const onRefreshOrders = jest.fn(() => Promise.resolve({ ok: true }));
  const tree = (props: Partial<React.ComponentProps<typeof Kitchen>>) => (
    <QueryClientProvider client={client}>
      <Kitchen
        businessId={1}
        kitchenEnabled
        kitchenStatusLoading={false}
        onKitchenStatusChange={jest.fn()}
        onOrderStatusChange={jest.fn()}
        onRefreshOrders={onRefreshOrders}
        globalOrders={board}
        globalOrdersLoaded
        {...props}
      />
    </QueryClientProvider>
  );
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const board = {};
  const { rerender } = render(tree({}));
  if (!screen.queryByText("Kitchen Display System")) {
    fireEvent.click((await screen.findAllByText("Launch KDS Mode"))[0]);
  }
  expect(await screen.findByText(/Live Updates/)).toBeInTheDocument();
  expect(screen.queryByTestId("kds-warnings")).not.toBeInTheDocument();

  for (const [props, text] of [
    [{ realtimeWarning: "realtimeDisconnected" }, /disconnected/],
    [{ globalOrdersFailed: true }, /out of date/],
    [{ globalOrdersCapped: true }, /oldest live orders/],
  ] as const) {
    rerender(tree({ ...props, globalOrdersLoadedAt: Date.now() }));
    expect(screen.getByTestId("kds-warnings")).toHaveTextContent(text);
    expect(screen.getByText(/Last updated \d/)).toBeInTheDocument();
    expect(screen.queryByText(/Live Updates/)).not.toBeInTheDocument();
  }
  // Offline is said at once, not after the polls have failed.
  mockIsOnline = false;
  rerender(tree({}));
  expect(screen.getByTestId("kds-warnings")).toHaveTextContent("You're offline.");
  expect(screen.queryByText(/Live Updates/)).not.toBeInTheDocument();
  mockIsOnline = true;
  rerender(tree({ globalOrdersFailed: true }));
  await waitFor(() => expect(onRefreshOrders).toHaveBeenCalledTimes(1));

  fireEvent.click(screen.getByText("Retry"));
  await waitFor(() => expect(onRefreshOrders).toHaveBeenCalledTimes(2));

  rerender(tree({}));
  expect(screen.getByText(/Live Updates/)).toBeInTheDocument();
});
