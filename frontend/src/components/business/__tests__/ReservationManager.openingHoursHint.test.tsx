/** @jest-environment jsdom */
/**
 * Bookings are only possible inside the opening hours. The settings screen has
 * to say so when no day is open, or the owner sees bookings switched on while
 * every guest is refused.
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useRouter: () => ({ replace: jest.fn(), push: jest.fn() }),
  usePathname: () => "/business/85/dashboard",
  useSearchParams: () =>
    new URLSearchParams("tab=reservations&sub=settings"),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

const mockAccessState = {
  access: null,
  loading: false,
  error: null as string | null,
  hasAccess: true,
  isSuspended: false,
  lockState: "active",
  aiConfigured: false,
  refetch: jest.fn(),
};

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => mockAccessState,
}));

const settingsBody = {
  min_party_size: 1,
  max_party_size: 10,
  max_advance_days: 30,
  default_duration: 90,
  min_advance_minutes: 30,
  slot_interval_minutes: 15,
  max_covers_per_slot: 50,
  hold_duration_minutes: 15,
  service_buffer_minutes: 0,
  no_show_grace_minutes: 15,
  reminder_hours_before: 2,
  cancellation_deadline: 2,
  allow_cancellation: true,
  allow_waitlist: true,
  auto_assign_tables: false,
  approval_mode: "auto",
  send_confirmation_email: true,
  send_reminder_email: true,
  external_partner_links: [],
};

const mockGetSettings = jest.fn(() =>
  Promise.resolve({ ...settingsBody, enabled: true }),
);
const mockGetHours = jest.fn();
const mockUpdateSettings = jest.fn();

jest.mock("@/api/reservations", () => ({
  reservationAPI: {
    getSettings: () => mockGetSettings(),
    updateSettings: (...args: unknown[]) => mockUpdateSettings(...args),
    getReservations: jest.fn(() =>
      Promise.resolve({
        reservations: [],
        total: 0,
        page: 1,
        page_size: 25,
        total_pages: 1,
      }),
    ),
    getReservation: jest.fn(),
    updateReservation: jest.fn(),
    createReservation: jest.fn(),
    cancelReservation: jest.fn(),
    checkIn: jest.fn(),
    markNoShow: jest.fn(),
    promoteWaitlist: jest.fn(),
    assignTable: jest.fn(),
    claimReservation: jest.fn(() => Promise.resolve({})),
    releaseReservation: jest.fn(() => Promise.resolve({})),
    getTableOptions: jest.fn(() => Promise.resolve({ tables: [] })),
    getStats: jest.fn(() =>
      Promise.resolve({
        total: 0,
        pending: 0,
        confirmed: 0,
        waitlist: 0,
        seated: 0,
        completed: 0,
        cancelled: 0,
        no_show: 0,
        covers: 0,
      }),
    ),
  },
  getAllUpcomingReservations: jest.fn(() =>
    Promise.resolve({
      items: [],
      metadata: { total: 0, page: 1, page_size: 100, total_pages: 1 },
      capped: false,
    }),
  ),
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusinessTables: jest.fn(() => Promise.resolve({ tables: [] })),
  },
  getBusiness: jest.fn(() =>
    Promise.resolve({ default_currency: "USD", timezone: "America/New_York" }),
  ),
  getBusinessOperatingHours: () => mockGetHours(),
}));

jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => ({ retriesExhausted: false, reconnect: jest.fn() }),
}));

let mockAuth: { staffData: unknown; isStaffUser: boolean } = {
  staffData: null,
  isStaffUser: false,
};
let mockPermissions: string[] = [];

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => mockAuth,
}));

jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    permissions: mockPermissions,
    rolePermissions: [],
    customGrants: [],
    isLoading: false,
    isError: false,
    refetch: jest.fn(),
  }),
}));

import ReservationManager from "../ReservationManager";


const day = (is_closed: boolean) => ({
  day_of_week: 1,
  open_time: "09:00",
  close_time: "17:00",
  is_closed,
});

describe("ReservationManager opening-hours hint", () => {
  beforeEach(() => {
    mockAuth = { staffData: null, isStaffUser: false };
    mockPermissions = [];
  });

  it.each([
    ["no hours", []],
    ["only closed days", [day(true)]],
  ])("shows the hint and a link to the hours with %s", async (_name, hours) => {
    mockGetHours.mockResolvedValue(hours);
    render(<ReservationManager businessId={85} />);
    expect(
      await screen.findByTestId("reservation-hours-hint"),
    ).toHaveTextContent("openingHoursMissing");
    expect(
      screen.getByRole("link", { name: /openingHoursLink/ }),
    ).toHaveAttribute(
      "href",
      "/business/85/dashboard?tab=business-page&section=operations",
    );
  });

  it("does not ask for the hours when the role may not read them", async () => {
    mockAuth = { staffData: { role: "host" }, isStaffUser: true };
    mockPermissions = ["reservations:read", "reservations:settings"];
    mockGetHours.mockClear();
    render(<ReservationManager businessId={85} />);
    await screen.findByLabelText(/settings\.minPartySize$/);
    expect(mockGetHours).not.toHaveBeenCalled();
  });

  it("leaves the link out for staff who cannot edit the hours", async () => {
    mockAuth = { staffData: { role: "host" }, isStaffUser: true };
    mockPermissions = ["reservations:read", "reservations:settings", "settings:read"];
    mockGetHours.mockResolvedValue([]);
    render(<ReservationManager businessId={85} />);
    await screen.findByTestId("reservation-hours-hint");
    expect(screen.queryByRole("link", { name: /openingHoursLink/ })).toBeNull();
  });

  it.each([
    ["a day is open", () => Promise.resolve([day(true), day(false)])],
    ["the hours could not be read", () => Promise.reject(new Error("503"))],
  ])("shows no hint when %s", async (_name, answer) => {
    mockGetHours.mockClear();
    mockGetHours.mockImplementation(answer);
    render(<ReservationManager businessId={85} />);
    await waitFor(() => expect(mockGetHours).toHaveBeenCalled());
    await screen.findByLabelText(/settings\.minPartySize$/);
    expect(screen.queryByTestId("reservation-hours-hint")).toBeNull();
  });
});

it("says reservations are off when a save finds them switched off elsewhere", async () => {
  mockGetHours.mockResolvedValue([day(false)]);
  render(<ReservationManager businessId={85} />);
  const max = await screen.findByLabelText(/settings\.maxPartySize$/);
  expect(
    screen.getByText("businessDashboard.reservations.shell.enabled"),
  ).toBeInTheDocument();

  const stored = { ...settingsBody, max_party_size: 8, enabled: false };
  mockUpdateSettings.mockResolvedValue(stored);
  mockGetSettings.mockResolvedValue(stored);
  fireEvent.change(max, { target: { value: "8" } });
  fireEvent.click(screen.getByRole("button", { name: /saveBar\.save$/ }));

  expect(
    await screen.findByText("businessDashboard.reservations.shell.disabled"),
  ).toBeInTheDocument();
  expect(
    screen.queryByText("businessDashboard.reservations.shell.enabled"),
  ).toBeNull();
});
