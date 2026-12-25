/** @jest-environment jsdom */
/**
 * Servers do not hold the analytics summary permission, so the floor grid must
 * read `/tables/status`. It used to wait for bills from a summary that was never
 * requested, which showed every occupied table as open.
 */

import React from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

// BusinessOverview reads the menu-item count via React Query now — wrap renders.
const renderWithQuery = (ui: React.ReactElement) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
  return render(
    <QueryClientProvider client={client}>{ui}</QueryClientProvider>,
  );
};

// --- Mocks -----------------------------------------------------------------

// Translation provider — return the key itself so assertions are deterministic
// regardless of locale state. Matches the pattern used by the AiWaiter tests.
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) =>
    key.endsWith(".freeTablesOf") ? "{free} of {total}" : key,
}));

// Business tier hook — pretend owner has full access.
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: jest.fn(),
}));

// Analytics + business APIs used by the overview.
jest.mock("@/api/analytics", () => ({
  analyticsApi: {
    getDashboardSummary: jest.fn(),
  },
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusinessTables: jest.fn(),
    getTablesWithStatus: jest.fn(),
  },
  getMenu: jest.fn(),
}));

jest.mock("@/api/inventory", () => ({
  inventoryApi: {
    getSummary: jest.fn(),
  },
}));

jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    protected: { getAllPlugins: jest.fn() },
    business: { getBusinessPlugins: jest.fn() },
  },
}));

jest.mock("@/api/directorConsole", () => ({
  getDirectorProactiveInsights: jest.fn(),
}));

// BusinessOverview now loads proactive insights via useProactiveInsights, which
// subscribes to the shared SSE stream. Stub the hook so the test doesn't open a
// real EventSource.
jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => ({ degraded: false, blocked: false, reconnect: jest.fn() }),
}));

// Children that make their own API calls — stub them out.
jest.mock("@/components/common/CurrencyConverter", () => ({
  __esModule: true,
  CurrencyPrice: ({ amount }: { amount: number }) => (
    <span data-testid="currency-price">${amount.toFixed(2)}</span>
  ),
}));

jest.mock("../overview/ProactiveInsights", () => ({
  __esModule: true,
  default: () => <div data-testid="proactive-insights" />,
}));

jest.mock("../ReservationsTodayCard", () => ({ __esModule: true, default: () => null }));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    // A server's grants that matter here: tables, but no analytics.
    permissions: [
      "business:read",
      "menu:read",
      "orders:read",
      "orders:write",
      "orders:status",
      "tables:read",
      "bills:read",
      "staff:read",
      "delivery:dispatch:read",
    ],
    rolePermissions: [],
    customGrants: [],
    isLoading: false,
    isError: false,
    refetch: () => {},
  }),
}));

// --- Imports (after mocks) -------------------------------------------------

import BusinessOverview from "@/components/business/BusinessOverview";
import { analyticsApi } from "@/api/analytics";
import { businessApi, getMenu } from "@/api/business";
import { inventoryApi } from "@/api/inventory";
import { pluginAPI } from "@/api/plugins";
import { getDirectorProactiveInsights } from "@/api/directorConsole";
import { useBusinessAccess } from "@/hooks/useBusinessAccess";
import { resetInstanceCacheForTests } from "@/hooks/useInstance";

// --- Fixtures --------------------------------------------------------------

const fakeBusiness = {
  id: 42,
  name: "Taqueria Verge",
  default_currency: "USD",
  display_currency: "USD",
} as any;

const dashboardFixture = {
  today: { revenue: 1234, tips: 50, transactions: 12, bills: 15 },
  week: {
    revenue: 8400,
    tips: 420,
    transactions: 90,
    bills: 110,
    unique_customers: 75,
    average_ticket: 28.5,
  },
  live: { active_bills: 3, active_bills_by_table: {} },
  top_items: [],
};

function primeMocks() {
  (useBusinessAccess as jest.Mock).mockReturnValue({
    access: null,
    loading: false,
    error: null,
    hasAccess: true,
    isSuspended: false,
    lockState: "active",
    aiConfigured: false,
    refetch: jest.fn(),
  });
  (analyticsApi.getDashboardSummary as jest.Mock).mockResolvedValue(
    dashboardFixture,
  );
  (businessApi.getBusinessTables as jest.Mock).mockResolvedValue({
    tables: [{ id: 1 }, { id: 2 }, { id: 3 }],
  });
  (getMenu as jest.Mock).mockResolvedValue({
    parsed_categories: [{ items: [{ id: "a" }, { id: "b" }] }],
  });
  (inventoryApi.getSummary as jest.Mock).mockResolvedValue({
    out_of_stock_items: 0,
    low_stock_items: 0,
    settings: { low_stock_warnings_enabled: true },
  });
  (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
    plugins: [],
  });
  (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
    plugins: [],
  });
  (getDirectorProactiveInsights as jest.Mock).mockResolvedValue({ insights: [] });
}

// --- Tests ---------------------------------------------------------------

const row = (id: number, status: string, bills: unknown[] = []) => ({
  table: { id, name: `T${id}`, capacity: 4 },
  status,
  active_bills: bills,
  active_bills_count: bills.length,
  seated_at: bills.length
    ? new Date(Date.now() - 25 * 60_000).toISOString()
    : null,
});

describe("BusinessOverview — server floor", () => {
  const getFloor = businessApi.getTablesWithStatus as jest.Mock;

  beforeEach(() => {
    jest.clearAllMocks();
    primeMocks();
  });

  afterEach(() => resetInstanceCacheForTests());

  it("shows each table's real status from the floor board", async () => {
    getFloor.mockResolvedValue({
      tables: [
        row(1, "available"),
        row(2, "occupied", [{ id: 90 }]),
        // Held by a kitchen ticket: occupied with no bill yet.
        row(3, "occupied"),
        row(4, "reserved"),
      ],
    });
    renderWithQuery(
      <BusinessOverview business={fakeBusiness} isStaffUser staffRole="server" />,
    );
    const card = async (name: string) =>
      (await screen.findByText(name)).closest("button")!;
    expect(await card("T1")).toHaveTextContent("tableGrid.available");
    expect(await card("T2")).toHaveTextContent("tableGrid.occupied");
    expect(await card("T2")).toHaveTextContent("tableGrid.minutesOpen");
    expect(await card("T3")).toHaveTextContent("tableGrid.occupied");
    expect(await card("T4")).toHaveTextContent("tableGrid.reserved");
    expect(analyticsApi.getDashboardSummary).not.toHaveBeenCalled();
  });

  it("tells a host how many tables are free, leaving out inactive ones", async () => {
    getFloor.mockResolvedValue({
      tables: [
        row(1, "available"),
        row(2, "occupied", [{ id: 90 }]),
        row(3, "reserved"),
        { ...row(4, "available"), table: { id: 4, name: "T4", is_active: false } },
      ],
    });
    renderWithQuery(
      <BusinessOverview business={fakeBusiness} isStaffUser staffRole="host" />,
    );
    const label = await screen.findByText(/overview\.freeTables$/);
    await waitFor(() =>
      expect(label.parentElement!.parentElement).toHaveTextContent(
        "1 of 3",
      ),
    );
  });

  it("offers counters only where they are in use, and never as the main button", async () => {
    getFloor.mockResolvedValue({ tables: [row(1, "available")] });
    const view = renderWithQuery(
      <BusinessOverview business={fakeBusiness} isStaffUser staffRole="server" />,
    );
    await screen.findByText("T1");
    expect(screen.queryByText(/counterShortcut$/)).toBeNull();
    expect(screen.queryByText(/counterService\.title$/)).toBeNull();
    view.unmount();

    renderWithQuery(
      <BusinessOverview
        business={{ ...fakeBusiness, counter_enabled: true }}
        isStaffUser
        staffRole="server"
      />,
    );
    const shortcut = await screen.findByText(/counterShortcut$/);
    expect(shortcut.className).not.toMatch(/(^|\s)bg-brand(\s|$)/);
    expect(screen.getByText(/counterService\.title$/)).toBeInTheDocument();
  });

  it("shows an error with retry when the floor fails to load", async () => {
    getFloor.mockRejectedValueOnce(new Error("down"));
    renderWithQuery(
      <BusinessOverview business={fakeBusiness} isStaffUser staffRole="server" />,
    );
    const banner = await screen.findByTestId("stale-widget-banner");
    expect(screen.queryByText(/tableGrid\.available/)).toBeNull();
    getFloor.mockResolvedValue({ tables: [row(1, "occupied")] });
    fireEvent.click(within(banner).getByRole("button"));
    expect(await screen.findByText("T1")).toBeInTheDocument();
  });
});

describe("BusinessOverview — ordering is off", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    primeMocks();
    (businessApi.getTablesWithStatus as jest.Mock).mockResolvedValue({ tables: [] });
  });

  it("tells the owner, with the button that turns it on", async () => {
    renderWithQuery(<BusinessOverview business={fakeBusiness} orderingOff />);
    const note = await screen.findByTestId("overview-ordering-off");
    expect(within(note).getByRole("button")).toBeInTheDocument();
  });

  it("stays quiet while ordering is on or its state is unknown", async () => {
    renderWithQuery(<BusinessOverview business={fakeBusiness} />);
    await waitFor(() =>
      expect(analyticsApi.getDashboardSummary).toHaveBeenCalled(),
    );
    expect(screen.queryByTestId("overview-ordering-off")).toBeNull();
  });

  it("does not ask a server, who cannot change it", async () => {
    (businessApi.getTablesWithStatus as jest.Mock).mockResolvedValue({
      tables: [row(1, "available")],
    });
    renderWithQuery(
      <BusinessOverview
        business={fakeBusiness}
        isStaffUser
        staffRole="server"
        orderingOff
      />,
    );
    await screen.findByText("T1");
    expect(screen.queryByTestId("overview-ordering-off")).toBeNull();
  });
});
