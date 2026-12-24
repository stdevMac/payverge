/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import HoursHistory from "./HoursHistory";
import { timeclockApi } from "@/api/timeclock";

jest.mock("@/api/timeclock");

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
