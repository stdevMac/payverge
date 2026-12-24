/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import RevenuePanel from "./RevenuePanel";
import MenuPanel from "./MenuPanel";
import ServiceTipsPanel from "./ServiceTipsPanel";
import { analyticsApi } from "@/api/analytics";

jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: jest.fn() }),
  usePathname: () => "/business/42/dashboard",
}));
jest.mock("@/api/analytics", () => ({
  __esModule: true,
  analyticsApi: {
    getSalesAnalytics: jest.fn(),
    getItemAnalytics: jest.fn(),
    getTipAnalytics: jest.fn(),
    getLiveBills: jest.fn().mockResolvedValue([]),
    getDashboardSummary: jest.fn().mockResolvedValue(null),
  },
}));
jest.mock("@/api/business", () => ({
  getBusiness: jest.fn().mockResolvedValue({ default_currency: "USD" }),
}));
const mockTimeseries = jest.fn();
jest.mock("@/hooks/useAnalyticsTimeseries", () => ({
  useAnalyticsTimeseries: () => mockTimeseries(),
}));
jest.mock("react-chartjs-2", () => ({
  Line: () => <div data-testid="line" />,
  Bar: () => <div data-testid="bar" />,
}));

const api = analyticsApi as unknown as Record<string, jest.Mock>;
const idle = { series: null, loading: false, error: null, refetch: jest.fn() };

describe("analytics panels — failed load", () => {
  let consoleError: jest.SpyInstance;

  beforeEach(() => {
    jest.clearAllMocks();
    mockTimeseries.mockReturnValue(idle);
    consoleError = jest.spyOn(console, "error").mockImplementation(() => {});
  });
  afterEach(() => consoleError.mockRestore());

  it.each([
    ["RevenuePanel", RevenuePanel, "getSalesAnalytics"],
    ["MenuPanel", MenuPanel, "getItemAnalytics"],
    ["ServiceTipsPanel", ServiceTipsPanel, "getTipAnalytics"],
  ] as const)(
    "%s keeps the period tabs and retries",
    async (_name, Panel, method) => {
      api[method].mockRejectedValue(new Error("down"));
      render(<Panel businessId="42" />);
      const retry = await screen.findByRole("button", { name: "Try again" });
      const tabs = screen.getAllByRole("tab");
      expect(tabs.length).toBeGreaterThan(1);

      const before = api[method].mock.calls.length;
      fireEvent.click(retry);
      await waitFor(() =>
        expect(api[method].mock.calls.length).toBeGreaterThan(before),
      );

      await screen.findByRole("button", { name: "Try again" });
      const again = api[method].mock.calls.length;
      fireEvent.click(
        screen
          .getAllByRole("tab")
          .find((tab) => tab.getAttribute("aria-selected") !== "true")!,
      );
      await waitFor(() =>
        expect(api[method].mock.calls.length).toBeGreaterThan(again),
      );
    },
  );

  it("separates a loading and a failed trend from an empty one", async () => {
    api.getSalesAnalytics.mockResolvedValue({
      total_revenue: 300,
      total_tips: 30,
      transaction_count: 14,
      bill_count: 12,
      unique_customers: 9,
      average_ticket: 25,
      payment_methods: {},
      hourly_breakdown: {},
    });
    const refetch = jest.fn();
    mockTimeseries.mockReturnValue({ ...idle, loading: true });
    const { rerender } = render(<RevenuePanel businessId="42" />);
    expect(await screen.findByTestId("trend-loading")).toBeInTheDocument();

    mockTimeseries.mockReturnValue({ ...idle, error: "down", refetch });
    rerender(<RevenuePanel businessId="42" />);
    expect(
      await screen.findByText("The daily trend did not load."),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(refetch).toHaveBeenCalled();
  });
});
