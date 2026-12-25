/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import HoursHistory from "./HoursHistory";
import { timeclockApi } from "@/api/timeclock";

jest.mock("@/api/timeclock");
const mockSettings = jest.fn();
jest.mock("@/api/scheduleSettings", () => ({
  scheduleSettingsApi: { get: () => mockSettings() },
}));
beforeEach(() => mockSettings.mockResolvedValue({ week_start_day: 1 }));

const labels = {
  title: "Hours",
  subtitle: "Your recent shifts",
  loading: "Loading…",
  empty: "No hours yet",
  weekTotal: "Week total",
  hoursUnit: "h",
  statusPending: "Pending",
  statusApproved: "Approved",
  statusRejected: "Not approved",
};

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

it("renders weekly worked hours and is money-free", async () => {
  (timeclockApi.listMineRange as jest.Mock).mockResolvedValue([
    { id: 1, clock_in_at: "2026-06-29T09:00:00Z", clock_out_at: "2026-06-29T17:00:00Z", break_minutes: 30, status: "approved", worked_minutes: 450, worked_hours: 7.5 },
  ]);
  const { container } = wrap(<HoursHistory businessId="1" labels={labels} locale="en" />);
  await waitFor(() => expect(screen.getAllByText(/7\.5/).length).toBeGreaterThan(0));
  expect(container.textContent || "").not.toMatch(/\$\d/);
});

it("shows rejected hours as rejected with the reason, and leaves them out of the total", async () => {
  (timeclockApi.listMineRange as jest.Mock).mockResolvedValue([
    { id: 1, clock_in_at: "2026-06-29T09:00:00Z", clock_out_at: "2026-06-29T17:00:00Z", break_minutes: 0, status: "pending_review", note: "", worked_minutes: 480, worked_hours: 8 },
    { id: 2, clock_in_at: "2026-06-30T09:00:00Z", clock_out_at: "2026-06-30T14:00:00Z", break_minutes: 0, status: "rejected", note: "forgot\nRejected: clock-out looks wrong", worked_minutes: 300, worked_hours: 5 },
  ]);
  wrap(<HoursHistory businessId="1" labels={labels} locale="en" />);
  expect(await screen.findByText("Not approved")).toBeInTheDocument();
  expect(screen.getByText("clock-out looks wrong")).toBeInTheDocument();
  expect(screen.getAllByText("Pending")).toHaveLength(1);
  expect(screen.getByText(/Week total/)).toHaveTextContent("Week total: 8.0h");
});

it.each([
  // Sunday 27 December 21:30 in Buenos Aires is already Monday in UTC.
  [1, ["Dec 28 – Jan 3", "Dec 21 – Dec 27"], ["3.0", "4.0"]],
  [0, ["Dec 27 – Jan 2"], ["7.0"]],
])("totals the venue's own week (first day %i)", async (week_start_day, weeks, totals) => {
  mockSettings.mockResolvedValue({
    week_start_day,
    timezone: "America/Argentina/Buenos_Aires",
  });
  (timeclockApi.listMineRange as jest.Mock).mockResolvedValue([
    { id: 1, clock_in_at: "2026-12-28T00:30:00Z", status: "approved", worked_minutes: 240 },
    { id: 2, clock_in_at: "2026-12-28T15:00:00Z", status: "approved", worked_minutes: 180 },
  ]);
  wrap(<HoursHistory businessId="1" labels={labels} locale="en" />);
  expect((await screen.findAllByText(/ – /)).map((node) => node.textContent)).toEqual(weeks);
  expect(screen.getAllByText(/Week total/).map((node) => node.textContent)).toEqual(
    totals.map((total) => `Week total: ${total}h`),
  );
});
