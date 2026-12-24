/** @jest-environment jsdom */
/**
 * Nothing collects driver ratings yet, so the column and the tile only show
 * when some driver has one. Uses the real NextUI table: it throws when a row has
 * another number of cells than the header.
 */
import React from "react";
import { render, screen } from "@testing-library/react";
import DriverPerformance from "../DriverPerformance";
import DriverScorecardModal from "../performance/DriverScorecardModal";
import { deliveryApi } from "@/api/delivery";

jest.mock("@/api/delivery", () => ({
  deliveryApi: {
    listDriverPerformance: jest.fn(),
    getDriverPerformance: jest.fn(),
  },
}));
jest.mock("../useDeliveryQueries", () => ({
  useDeliveryBusiness: () => ({ data: { default_currency: "USD" } }),
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showError: jest.fn(), showSuccess: jest.fn() }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const mockList = deliveryApi.listDriverPerformance as jest.Mock;
const mockDetail = deliveryApi.getDriverPerformance as jest.Mock;

const driver = (id: number, rating: number | null) => ({
  driver_id: id,
  driver_name: `Driver ${id}`,
  status: "online",
  is_active: true,
  completed_today: 3,
  completed_week: 12,
  completed_all_time: 200,
  cancelled_count: 0,
  failed_count: 0,
  in_progress_count: 0,
  avg_pickup_minutes: 4,
  avg_delivery_minutes: 28,
  on_time_rate: 0.9,
  average_rating: rating,
  gross_fees_collected: 0,
  gross_tips_collected: 0,
  active_queue: [
    {
      delivery_id: 9,
      delivery_number: "DEL-9",
      status: "picked_up",
      customer_name: "Bob",
      address_short: "1 Main",
      estimated_delivery_time: "2026-05-03T12:30:00Z",
      delivery_fee: 5,
      driver_tip: 1,
    },
  ],
});

const RATING = /performance\.columns\.rating/;

it("hides the rating column while no driver has a rating", async () => {
  mockList.mockResolvedValue({ drivers: [driver(1, null), driver(2, null)] });
  render(<DriverPerformance businessId={1} />);
  expect(await screen.findByText("Driver 2")).toBeInTheDocument();
  expect(screen.queryByText(RATING)).not.toBeInTheDocument();
});

it("shows the rating column as soon as one driver has a rating", async () => {
  mockList.mockResolvedValue({ drivers: [driver(1, null), driver(2, 4.6)] });
  render(<DriverPerformance businessId={1} />);
  expect(await screen.findByText("4.6")).toBeInTheDocument();
  expect(screen.getByText(RATING)).toBeInTheDocument();
});

const scorecard = (timeZone?: string) =>
  render(
    <DriverScorecardModal
      isOpen
      onClose={jest.fn()}
      businessId={1}
      driverId={1}
      tString={(k) => k}
      timeZone={timeZone}
    />,
  );

it("shows a rating on the scorecard only when there is one", async () => {
  mockDetail.mockResolvedValue(driver(1, null));
  const { unmount } = scorecard();
  await screen.findByText("90%");
  expect(screen.queryByText("performance.kpi.rating")).not.toBeInTheDocument();
  unmount();

  mockDetail.mockResolvedValue(driver(1, 4.6));
  scorecard();
  expect(await screen.findByText("4.6")).toBeInTheDocument();
});

it.each([
  ["Asia/Tokyo", /9:30\sPM/],
  ["America/Argentina/Buenos_Aires", /9:30\sAM/],
])("shows queue times in the venue's timezone (%s)", async (zone, time) => {
  mockDetail.mockResolvedValue(driver(1, null));
  scorecard(zone);
  expect(await screen.findByText(time)).toBeInTheDocument();
});
