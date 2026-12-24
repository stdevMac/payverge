/** @jest-environment jsdom */
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import MenuPanel from "./MenuPanel";
import { analyticsApi } from "@/api/analytics";

jest.mock("@/api/analytics", () => ({ __esModule: true, analyticsApi: { getItemAnalytics: jest.fn() } }));
jest.mock("@/api/business", () => ({ getBusiness: jest.fn().mockResolvedValue({ default_currency: "USD" }) }));

const performance = (
  items: Array<{ category: string; total_sold: number; revenue: number; [field: string]: string | number }>,
  summary = {},
) => ({
  items,
  summary: {
    item_count: items.length,
    items_sold: items.reduce((sum, i) => sum + i.total_sold, 0),
    revenue: items.reduce((sum, i) => sum + i.revenue, 0),
    offer_discounts: 0,
    categories: items.map((i) => ({ name: i.category, item_count: 1, total_sold: i.total_sold, revenue: i.revenue })),
    ...summary,
  },
});

describe("MenuPanel", () => {
  it("takes the totals from the summary, not from the capped list", async () => {
    (analyticsApi.getItemAnalytics as jest.Mock).mockResolvedValue(
      performance(
        Array.from({ length: 100 }, (_, i) => ({
          item_id: `${i}`, item_name: `Dish ${i}`, category: "Mains", total_sold: 1, revenue: 10, bills_featured: 1, avg_price: 10, popularity_rank: 1,
        })),
        {
          item_count: 160, items_sold: 1234, revenue: 5000, offer_discounts: 200,
          categories: [{ name: "Wine", item_count: 60, total_sold: 80, revenue: 4321 }],
        },
      ),
    );
    render(<MenuPanel businessId="42" currency="USD" />);
    expect(await screen.findByText("160")).toBeInTheDocument();
    expect(screen.getByText("$5,000.00")).toBeInTheDocument();
    expect(screen.getByText("1234")).toBeInTheDocument();
    expect(screen.getByText("$4,321.00")).toBeInTheDocument();
    expect(screen.getByText(/^Top 100 of 160 items by revenue/)).toBeInTheDocument();
    expect(screen.getByText("Total revenue is after $200.00 in offer discounts.")).toBeInTheDocument();
  });

  it("renders ranked top items (no doughnut) and the item table", async () => {
    (analyticsApi.getItemAnalytics as jest.Mock).mockResolvedValue(performance([
      { item_id: "1", item_name: "Burger", category: "Mains", total_sold: 40, revenue: 400, bills_featured: 30, avg_price: 10, popularity_rank: 1 },
      { item_id: "2", item_name: "Fries", category: "Sides", total_sold: 25, revenue: 100, bills_featured: 20, avg_price: 4, popularity_rank: 2 },
    ]));
    render(<MenuPanel businessId="42" />);
    await waitFor(() => expect(screen.getByRole("list", { name: /top items/i })).toBeInTheDocument());
    // "Burger" appears in both the ranked list and the detail table — use getAllByText
    expect(screen.getAllByText("Burger").length).toBeGreaterThan(0);
    expect(screen.getByRole("list", { name: /categor/i })).toBeInTheDocument();
  });

  it("navigates to Menu Builder with the item name search (wave 4)", async () => {
    (analyticsApi.getItemAnalytics as jest.Mock).mockResolvedValue(performance([
      { item_id: "1", item_name: "Burger", category: "Mains", total_sold: 40, revenue: 400, bills_featured: 30, avg_price: 10, popularity_rank: 1 },
    ]));
    const onNavigateToTab = jest.fn();
    render(
      <MenuPanel businessId="42" onNavigateToTab={onNavigateToTab} />,
    );
    const link = await screen.findByRole("button", {
      name: "View in Menu Builder",
    });
    fireEvent.click(link);
    expect(onNavigateToTab).toHaveBeenCalledWith("menu?menuSearch=Burger");
  });
});
