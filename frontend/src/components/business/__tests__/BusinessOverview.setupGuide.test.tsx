/** @jest-environment jsdom */
/** The card, the greeting and the quick actions never name different next steps. */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import BusinessOverview from "../BusinessOverview";
import { getSetupStatus } from "@/api/onboarding";
import { analyticsApi } from "@/api/analytics";
import { businessApi } from "@/api/business";
import { inventoryApi } from "@/api/inventory";
import { pluginAPI } from "@/api/plugins";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    access: null,
    hasAccess: true,
    isSuspended: false,
    loading: false,
    aiConfigured: false,
  }),
}));
let mockPermissions: string[] = [];
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: mockPermissions }),
}));
jest.mock("@/hooks/useProactiveInsights", () => ({
  useProactiveInsights: () => ({ insights: [], loading: false }),
}));
jest.mock("@/lib/analytics/activationEvents", () => ({
  trackOptionalActivationEvent: jest.fn(() => Promise.resolve()),
  safeActivationToken: (value: string) => value,
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: jest.requireActual("@/i18n/getTranslation").getTranslation,
}));
jest.mock("@/api/onboarding", () => ({
  getSetupStatus: jest.fn(),
  completeOnboarding: jest.fn(() =>
    Promise.resolve({ completed_at: "2026-12-24T00:00:00Z" }),
  ),
}));
jest.mock("@/api/business", () => ({
  businessApi: { getBusinessTables: jest.fn() },
}));
jest.mock("@/api/analytics", () => ({
  analyticsApi: { getDashboardSummary: jest.fn() },
}));
jest.mock("@/api/inventory", () => ({
  inventoryApi: { getSummary: jest.fn() },
}));
jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    protected: { getAllPlugins: jest.fn() },
    business: { getBusinessPlugins: jest.fn() },
  },
}));

const status = (done: { menu: boolean; tables: boolean }, extra = {}) => ({
  steps: {
    business_profile: { done: true },
    menu: { done: done.menu, categories: 0, items: 0 },
    tables: { done: done.tables, count: 0 },
    staff: { done: false, count: 0 },
    payment: { done: false, count: 0 },
  },
  completed_count: 1,
  total_count: 5,
  required_done: done.menu && done.tables,
  all_done: false,
  has_first_order: false,
  has_first_paid_bill: false,
  ...extra,
});

const business = {
  id: 9,
  name: "Cafe Uno",
  onboarding_completed_at: null,
  address: { country: "US" },
} as any;

function renderOverview(props: Record<string, unknown> = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
  return render(
    <QueryClientProvider client={client}>
      <BusinessOverview business={business} {...props} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  sessionStorage.clear();
  setInstanceForTests(
    parseInstanceInfo({
      product_name: "Payverge",
      registration_mode: "open",
      features: {},
      demo: { enabled: false },
    }),
  );
  (analyticsApi.getDashboardSummary as jest.Mock).mockResolvedValue({
    live: { active_bills: 0 },
    today: { bills: 0 },
  });
  (businessApi.getBusinessTables as jest.Mock).mockResolvedValue({
    tables: [],
  });
  (inventoryApi.getSummary as jest.Mock).mockResolvedValue(null);
  (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
    plugins: [{ id: 1, name: "stripe", display_name: "Stripe" }],
  });
  (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
    plugins: [],
  });
});
afterAll(() => resetInstanceCacheForTests());

it("an empty venue hears one next step, a welcome and no zeros", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValue(
    status({ menu: false, tables: false }),
  );
  renderOverview();

  expect(await screen.findByTestId("setup-guide-next")).toHaveTextContent(
    "Add your menu",
  );
  expect(
    screen.getByText("2 steps left before you can take orders"),
  ).toBeInTheDocument();
  await waitFor(() =>
    expect(pluginAPI.business.getBusinessPlugins).toHaveBeenCalled(),
  );
  const heading = screen.getByRole("heading", { level: 1 });
  expect(heading).toHaveTextContent(/^Welcome to\s*Cafe Uno/);
  expect(
    await screen.findByText("Your sales will show here after the first order."),
  ).toBeInTheDocument();
  expect(screen.queryByRole("heading", { name: /quick actions/i })).toBeNull();
  // Cards appear once, as an offer inside the card, not in the greeting.
  expect(
    screen.getAllByText("You take cash today. Add cards when you're ready."),
  ).toHaveLength(1);
  expect(screen.queryByText(/accept payments/i)).toBeNull();
});

it("brings the quick actions back when the card is hidden for today", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValue(
    status({ menu: false, tables: true }),
  );
  renderOverview();
  fireEvent.click(await screen.findByText("Hide for today"));
  expect(
    await screen.findByRole("heading", { name: /quick actions/i }),
  ).toBeInTheDocument();
});

it("after a cash sale, nothing says the venue cannot take payments", async () => {
  localStorage.setItem("payverge_hub_service_seen_9", "1");
  localStorage.setItem("payverge_hub_unpaid_day_9", new Date().toDateString());
  (getSetupStatus as jest.Mock).mockResolvedValue(
    status(
      { menu: true, tables: true },
      { has_first_order: true, has_first_paid_bill: true },
    ),
  );
  (analyticsApi.getDashboardSummary as jest.Mock).mockResolvedValue({
    live: { active_bills: 0 },
    today: { bills: 1, collected_revenue: 12 },
  });
  const { container } = renderOverview();
  expect(
    await screen.findByText(/^First payment received: \$12\.00/),
  ).toBeInTheDocument();
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    /^Welcome back to/,
  );
  expect(container).not.toHaveTextContent(
    /accept(ing)? payments|connect a payment method|will show here/i,
  );
});

it("does not say welcome back before the first payment", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValue(
    status({ menu: true, tables: true }),
  );
  renderOverview();
  await screen.findByText("Your sales will show here after the first order.");
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    /^Welcome to\s*Cafe Uno$/,
  );
});

it.each(["kitchen", "host", "server", "manager"])(
  "greets a %s with the venue name only",
  async (staffRole) => {
    (getSetupStatus as jest.Mock).mockResolvedValue(
      status({ menu: true, tables: true }),
    );
    renderOverview({ isStaffUser: true, staffRole });
    expect(
      await screen.findByRole("heading", { level: 1 }),
    ).toHaveTextContent(/^Welcome to\s*Cafe Uno$/);
  },
);

it("a manager gets the same guide, limited to their tabs", async () => {
  mockPermissions = ["menu:read", "menu:write"];
  (getSetupStatus as jest.Mock).mockResolvedValue(
    status({ menu: false, tables: true }),
  );
  renderOverview({
    isStaffUser: true,
    staffRole: "manager",
  });
  expect(await screen.findByTestId("setup-guide-next")).toHaveTextContent(
    "Add your menu",
  );
  expect(screen.queryByText("When you're ready")).toBeNull();
});
