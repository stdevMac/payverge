/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import StaffTodayHome, {
  type StaffTodayHomeLabels,
} from "./StaffTodayHome";
import type { TodayCardLabels } from "./TodayCard";
import type { StaffData } from "@/utils/staffAuth";
import { scheduleApi } from "@/api/schedule";
import { useStaffRealtime } from "@/hooks/useStaffRealtime";

jest.mock("@/hooks/useStaffRealtime", () => ({
  useStaffRealtime: jest.fn(),
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: jest.fn() }),
}));
jest.mock("@/api/schedule", () => ({
  scheduleApi: { get: jest.fn().mockResolvedValue({ shifts: [] }) },
}));
jest.mock("@/api/scheduleSettings", () => ({
  scheduleSettingsApi: { get: jest.fn().mockResolvedValue({ week_start_day: 1 }) },
}));
jest.mock("@/api/positions", () => ({
  positionsApi: { list: jest.fn().mockResolvedValue([]) },
}));
jest.mock("@/api/coverage", () => ({
  coverageApi: {
    listOpen: jest.fn().mockResolvedValue({ open_shifts: [] }),
    listMine: jest.fn().mockResolvedValue({ claims: [], swaps: [] }),
    claim: jest.fn(),
  },
}));
jest.mock("@/api/availability", () => ({
  availabilityApi: { listTimeOff: jest.fn().mockResolvedValue([]) },
}));
jest.mock("@/api/engagement", () => ({
  checklistsApi: { listRuns: jest.fn().mockResolvedValue([]) },
}));
jest.mock("@/api/chat", () => ({
  chatApi: {
    listAnnouncements: jest
      .fn()
      .mockResolvedValue({ announcements: [], acked: {} }),
    ackAnnouncement: jest.fn(),
  },
}));
jest.mock("@/api/timeclock", () => ({
  timeclockApi: {
    myTimesheet: jest.fn().mockResolvedValue([]),
    clockIn: jest.fn(),
    clockOut: jest.fn(),
    addBreak: jest.fn(),
  },
}));

const staff: StaffData = {
  id: 7,
  name: "Dana",
  email: "dana@example.com",
  role: "server",
  business_id: 42,
  business_name: "Cafe 42",
  business_slug: "cafe-42",
  is_active: true,
};

const clockLabels: TodayCardLabels = {
  title: "Today",
  serviceToolsTitle: "Service tools",
  serviceToolsDescription: "Open the tools you use during your shift.",
  serviceToolsOpen: "Open service tools",
  loading: "Loading your day",
  clockIn: "Clock in",
  clockOut: "Clock out",
  clockingIn: "Clocking in",
  clockingOut: "Clocking out",
  onTheClock: "On the clock",
  sinceTemplate: "Since {time}",
  notClockedIn: "You're not clocked in yet.",
  workedToday: "Worked today",
  breakLabel: "Add a break",
  breakPreset: "+{minutes}m",
  hoursUnit: "h",
  minutesUnit: "m",
  clockInError: "err",
  clockOutError: "err",
  breakError: "err",
};

const labels: StaffTodayHomeLabels = {
  nextShiftTitle: "Your next shift",
  onShiftNow: "On shift now",
  startsInMinutes: "Starts in {minutes}m",
  startsInHours: "Starts in {hours}h {minutes}m",
  startsTomorrow: "Tomorrow at {time}",
  noNextShiftTitle: "No upcoming shifts",
  noNextShiftHint: "You're all clear.",
  moreThisWeek: "{count} more coming up",
  seeSchedule: "See full schedule",
  positionFallback: "Shift",
  loading: "Loading your day…",
  openShiftsTitle: "Open shifts to pick up",
  claim: "Claim",
  claiming: "Claiming…",
  claimPending: "Waiting for your manager",
  claimSuccess: "Claim sent",
  overlap: "You already work then",
  overlapError: "Check your shifts",
  seeAllOpen: "See all open shifts",
  pendingTitle: "Your pending requests",
  pendingCoverage: "{count} coverage",
  pendingTimeOff: "{count} time off",
  manageRequests: "Manage requests",
  checklistTitle: "Today's checklist",
  checklistRemaining: "{count} left to finish",
  checklistDone: "All done",
  openChecklist: "Open checklist",
  announcementTitle: "Latest announcement",
  acknowledge: "Acknowledge",
  acknowledging: "Acknowledging…",
  acknowledged: "Acknowledged",
  ackSuccess: "Thanks",
  allAnnouncements: "All announcements",
  actionError: "Something went wrong.",
};

function renderHome(onOpenSection = jest.fn()) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <StaffTodayHome
        staff={staff}
        locale="en"
        labels={labels}
        clockLabels={clockLabels}
        onOpenSchedule={jest.fn()}
        onOpenSection={onOpenSection}
      />
    </QueryClientProvider>,
  );
}

describe("StaffTodayHome layout priority", () => {
  it("renders the clock-in card above the next-shift card", async () => {
    renderHome();

    // Clock-in action is the primary above-the-fold control.
    await screen.findByRole("button", { name: "Clock in" });

    const clockSection = screen.getByRole("region", { name: "Today" });
    const nextShiftSection = screen.getByRole("region", {
      name: "Your next shift",
    });

    // Clock card precedes the next-shift card in DOM order.
    const position = clockSection.compareDocumentPosition(nextShiftSection);
    expect(position & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("keeps the next-shift card present as a secondary surface", async () => {
    renderHome();
    await waitFor(() =>
      expect(
        screen.getByRole("region", { name: "Your next shift" }),
      ).toBeInTheDocument(),
    );
    // Staff-facing guard: never a dollar amount.
    expect(document.body.textContent).not.toMatch(/\$\d/);
  });
});

describe("StaffTodayHome live refresh", () => {
  it.each(["onSwapDecided", "onOpenShiftDecided"] as const)(
    "refetches my shifts on %s",
    async (event) => {
      renderHome();
      const get = scheduleApi.get as jest.Mock;
      await waitFor(() => expect(get).toHaveBeenCalled());
      await screen.findByRole("region", { name: "Your next shift" });
      const before = get.mock.calls.length;
      const handlers = (useStaffRealtime as jest.Mock).mock.lastCall[0];
      act(() => handlers[event]());
      await waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(before));
    },
  );
});

describe("StaffTodayHome pending requests", () => {
  const { availabilityApi } = jest.requireMock("@/api/availability");
  const { coverageApi } = jest.requireMock("@/api/coverage");

  it.each([
    ["timeoff", []],
    ["coverage", [{ id: 1, shift_id: 2, status: "pending", created_at: "" }]],
  ])("opens %s when that is where requests are waiting", async (section, claims) => {
    availabilityApi.listTimeOff.mockResolvedValueOnce([
      { id: 5, staff_id: 7, status: "pending" },
      // A manager gets the requests of the whole team.
      { id: 6, staff_id: 8, status: "pending" },
    ]);
    coverageApi.listMine.mockResolvedValueOnce({ claims, swaps: [] });
    const onOpenSection = jest.fn();
    renderHome(onOpenSection);
    expect(await screen.findByText("1 time off")).toBeInTheDocument();
    if (claims.length > 0) {
      expect(await screen.findByText("1 coverage")).toBeInTheDocument();
    }
    fireEvent.click(screen.getByRole("button", { name: /Manage requests/ }));
    expect(onOpenSection).toHaveBeenCalledWith(section);
  });
});

describe("StaffTodayHome next shift when the schedule does not load", () => {
  const get = scheduleApi.get as jest.Mock;
  afterEach(() => get.mockReset().mockResolvedValue({ shifts: [] }));

  it("offers a retry instead of saying there are no shifts", async () => {
    get.mockRejectedValue(new Error("offline"));
    renderHome();
    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(screen.queryByText("No upcoming shifts")).not.toBeInTheDocument();
    get.mockResolvedValue({ shifts: [] });
    fireEvent.click(retry);
    expect(await screen.findByText("No upcoming shifts")).toBeInTheDocument();
  });

  it("does not present next week's shift as the next one while this week is unknown", async () => {
    const start = Date.now() + 8 * 24 * 60 * 60 * 1000;
    get.mockRejectedValueOnce(new Error("offline")).mockResolvedValue({
      shifts: [
        {
          id: 1, staff_id: 7, position_id: 2, status: "filled", published: true,
          starts_at: new Date(start).toISOString(),
          ends_at: new Date(start + 4 * 60 * 60 * 1000).toISOString(),
        },
      ],
    });
    renderHome();
    expect(await screen.findByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(screen.queryByText("See full schedule")).not.toBeInTheDocument();
  });
});

it("shows a claimed shift as waiting, not as free to claim again", async () => {
  const { coverageApi } = jest.requireMock("@/api/coverage");
  coverageApi.listOpen.mockResolvedValueOnce({
    open_shifts: [
      { shift_id: 2, position_id: 1, starts_at: "2026-07-01T16:00:00Z", ends_at: "2026-07-01T22:00:00Z", break_minutes: 0 },
    ],
  });
  coverageApi.listMine.mockResolvedValueOnce({
    claims: [{ id: 1, shift_id: 2, status: "pending", created_at: "" }],
    swaps: [],
  });
  renderHome();
  expect(await screen.findByText("Waiting for your manager")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Claim" })).not.toBeInTheDocument();
});

it("warns that a shift double-books me and claims it knowingly", async () => {
  const { coverageApi } = jest.requireMock("@/api/coverage");
  const shift = { position_id: 1, starts_at: "2026-07-01T16:00:00Z", ends_at: "2026-07-01T22:00:00Z", break_minutes: 0 };
  coverageApi.listOpen.mockResolvedValueOnce({
    open_shifts: [{ ...shift, shift_id: 2, double_books: true }, { ...shift, shift_id: 3 }],
  });
  coverageApi.claim.mockResolvedValue({});
  renderHome();
  expect(await screen.findAllByText("You already work then")).toHaveLength(1);
  fireEvent.click(screen.getAllByRole("button", { name: "Claim" })[0]);
  await waitFor(() => expect(coverageApi.claim).toHaveBeenCalledWith("42", 2, true));
});

it("picks today's checklist by the venue's date, not the phone's", async () => {
  // At any moment one of these two venues is on another date than this device.
  const { checklistsApi } = jest.requireMock("@/api/engagement");
  const { scheduleSettingsApi } = jest.requireMock("@/api/scheduleSettings");
  for (const timezone of ["Pacific/Kiritimati", "Pacific/Midway"]) {
    const day = new Intl.DateTimeFormat("en-CA", { timeZone: timezone }).format(new Date());
    scheduleSettingsApi.get.mockResolvedValueOnce({ week_start_day: 1, timezone });
    checklistsApi.listRuns.mockResolvedValueOnce([
      { id: 1, for_date: `${day}T00:00:00Z`, status: "pending" },
    ]);
    const { unmount } = renderHome();
    expect(await screen.findByText("1 left to finish")).toBeInTheDocument();
    unmount();
  }
});

describe("StaffTodayHome after midnight", () => {
  const get = scheduleApi.get as jest.Mock;
  const { checklistsApi } = jest.requireMock("@/api/engagement");
  const { scheduleSettingsApi } = jest.requireMock("@/api/scheduleSettings");
  const { timeclockApi } = jest.requireMock("@/api/timeclock");
  // Monday 28 December, 00:30 at the venue; its week starts on Monday.
  const now = new Date("2026-12-28T00:30:00Z").getTime();
  const shift = {
    id: 1, staff_id: 7, position_id: 2, status: "filled", published: true,
    starts_at: "2026-12-27T18:00:00Z", ends_at: "2026-12-28T02:00:00Z",
  };
  const lists = [
    { id: 1, for_date: "2026-12-27T00:00:00Z", status: "in_progress" },
    { id: 2, for_date: "2026-12-26T00:00:00Z", status: "pending" },
  ];

  beforeEach(() => {
    jest.spyOn(Date, "now").mockReturnValue(now);
    scheduleSettingsApi.get.mockResolvedValue({ week_start_day: 1, timezone: "UTC" });
    checklistsApi.listRuns.mockResolvedValue(lists);
  });
  afterEach(() => {
    jest.restoreAllMocks();
    get.mockReset().mockResolvedValue({ shifts: [] });
    scheduleSettingsApi.get.mockReset().mockResolvedValue({ week_start_day: 1 });
    checklistsApi.listRuns.mockReset().mockResolvedValue([]);
    timeclockApi.myTimesheet.mockReset().mockResolvedValue([]);
  });

  it("still shows the shift filed under last week, and its checklist", async () => {
    get.mockImplementation(async (_id: string, week: string) => ({
      shifts: week === "2026-12-21" ? [shift] : [],
    }));
    renderHome();
    expect(await screen.findByText("On shift now")).toBeInTheDocument();
    expect(await screen.findByText("1 left to finish")).toBeInTheDocument();
  });

  it("keeps last evening's checklist for someone still clocked in", async () => {
    timeclockApi.myTimesheet.mockResolvedValue([
      { id: 9, status: "open", clock_in_at: "2026-12-27T18:00:00Z" },
    ]);
    renderHome();
    expect(await screen.findByText("1 left to finish")).toBeInTheDocument();
  });

  it("keeps it for everyone until the venue's day turns", async () => {
    scheduleSettingsApi.get.mockResolvedValue({
      week_start_day: 1, timezone: "UTC", service_day_start_minute: 240,
    });
    renderHome();
    expect(await screen.findByText("1 left to finish")).toBeInTheDocument();
  });

  it("drops it once that evening is over", async () => {
    get.mockResolvedValue({ shifts: [] });
    renderHome();
    expect(await screen.findByText("No upcoming shifts")).toBeInTheDocument();
    await waitFor(() => expect(checklistsApi.listRuns).toHaveBeenCalled());
    expect(screen.queryByText("1 left to finish")).not.toBeInTheDocument();
  });
});
