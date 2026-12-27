/** @jest-environment jsdom */
/**
 * What the host sees after booking, assigning a table and seating. The server
 * decides whether a time fits the opening hours; the form shows its answer.
 */
import React from "react";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import toast from "react-hot-toast";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => {
    const leaf = key.replace(/^businessDashboard\.reservations\./, "");
    const map: Record<string, string> = {
      createReservation: "Create reservation",
      "modals.create.title": "New reservation",
      "modals.create.subtitle": "Add a guest",
      "modals.create.cancel": "Cancel",
      "modals.create.create": "Create",
      "modals.create.customerInfo": "Customer",
      "modals.create.customerName": "Name",
      "modals.edit.customerName": "Name",
      "modals.edit.save": "Save",
      "modals.create.customerPhone": "Phone",
      "modals.create.customerEmail": "Email",
      "modals.create.reservationDetails": "Details",
      "modals.create.partySize": "Party size",
      "modals.create.dateTime": "Date and time",
      "modals.create.duration": "Duration",
      minutes: "min",
      "modals.create.additionalInfo": "More",
      "modals.create.specialRequests": "Special",
      "modals.create.specialRequestsPlaceholder": "",
      "modals.create.notes": "Notes",
      "modals.create.notesPlaceholder": "",
      "timeEntry.modeLabel": "Time zone",
      "timeEntry.business": "Business",
      "timeEntry.device": "Device",
      "timeEntry.preview": "Preview",
      "occupancy.available": "Available",
      "occupancy.occupied": "Occupied",
      "occupancy.staleOccupied": "Stale",
      "occupancy.override": "Override",
      "occupancy.overrideRequired": "Override required",
      "occupancy.reservationConflict": "Conflict",
      "occupancy.capacityConflict": "Capacity",
      moreReservationActionsAria: "More actions",
      viewReservationAria: "View",
      seat: "Seat",
      markSeated: "Mark seated",
      edit: "Edit",
      cancel: "Cancel booking",
      close: "Close",
      "form.assignFromAllTables": "All tables",
      "empty.todayTitle": "No reservations today",
      "empty.viewUpcomingAction": "View upcoming",
    };
    return map[leaf] ?? key;
  },
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    access: null,
    loading: false,
    error: null,
    hasAccess: true,
    isSuspended: false,
    lockState: "active",
    aiConfigured: false,
    refetch: jest.fn(),
  }),
}));

type CreateReservationArgs = Parameters<
  typeof import("@/api/reservations").reservationAPI.createReservation
>;

const mockCreate = jest.fn((..._args: CreateReservationArgs) =>
  Promise.resolve({ id: 1 } as Record<string, unknown>),
);
let mockRows: Record<string, unknown>[] = [];
const mockUpdate = jest.fn((..._args: unknown[]) =>
  Promise.resolve({} as Record<string, unknown>),
);
const mockPromote = jest.fn((..._args: unknown[]) => Promise.resolve({}));
const mockAssign = jest.fn((..._args: unknown[]) => Promise.resolve({}));
const mockCheckIn = jest.fn((..._args: unknown[]) => Promise.resolve({}));

// Lunch and dinner every day.
const mockHours = [0, 1, 2, 3, 4, 5, 6].flatMap((day_of_week) =>
  [
    ["12:00", "15:00"],
    ["19:00", "23:00"],
  ].map(([open_time, close_time], index) => ({
    id: day_of_week * 2 + index + 1,
    business_id: 48,
    day_of_week,
    open_time,
    close_time,
    is_closed: false,
    created_at: "",
    updated_at: "",
  })),
);

let mockSpecialDates: { exception_date: string; is_closed: boolean }[] = [];

jest.mock("@/api/reservations", () => ({
  reservationAPI: {
    getReservations: jest.fn(() =>
      Promise.resolve({
        reservations: mockRows,
        total: mockRows.length,
        page: 1,
        page_size: 25,
        total_pages: 1,
      }),
    ),
    getSettings: () =>
      Promise.resolve({
        enabled: true,
        min_party_size: 1,
        max_party_size: 10,
        max_advance_days: 30,
        default_duration: 90,
        min_advance_minutes: 0,
        slot_interval_minutes: 15,
        max_covers_per_slot: 50,
        hold_duration_minutes: 15,
        service_buffer_minutes: 15,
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
      }),
    getReservation: jest.fn(() => Promise.resolve(mockRows[0])),
    updateReservation: (...args: unknown[]) => mockUpdate(...args),
    createReservation: (...args: CreateReservationArgs) => mockCreate(...args),
    cancelReservation: jest.fn(),
    checkIn: (...args: unknown[]) => mockCheckIn(...args),
    markNoShow: jest.fn(),
    promoteWaitlist: (...args: unknown[]) => mockPromote(...args),
    assignTable: (...args: unknown[]) => mockAssign(...args),
    claimReservation: jest.fn(() => Promise.resolve({})),
    releaseReservation: jest.fn(() => Promise.resolve({})),
    getTableOptions: jest.fn(() =>
      Promise.resolve({
        tables: [
          { id: 5, name: "Table 5", capacity: 4, reservation_available: true, recommended: true },
        ],
      }),
    ),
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
      }),
    ),
  },
  getReservationClaimConflict: () => null,
  getAllUpcomingReservations: jest.fn(() =>
    Promise.resolve({
      items: mockRows,
      metadata: { total: mockRows.length, page: 1, page_size: 100, total_pages: 1 },
      capped: false,
    }),
  ),
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusinessTables: jest.fn(() =>
      Promise.resolve({
        tables: [
          { id: 5, name: "Table 5", capacity: 4, is_active: true, is_reservable: true },
        ],
      }),
    ),
  },
  getBusiness: jest.fn(() =>
    Promise.resolve({ default_currency: "USD", timezone: "UTC" }),
  ),
  getBusinessOperatingHours: jest.fn(() => Promise.resolve(mockHours)),
  getBusinessOperatingExceptions: jest.fn(() => Promise.resolve(mockSpecialDates)),
}));

let mockLive: {
  onEvent: (event: { type: string; data: Record<string, unknown> }) => void;
  onReconnect: () => void;
};
jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: (options: typeof mockLive) => {
    mockLive = options;
    return { retriesExhausted: false, reconnect: jest.fn() };
  },
}));

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ staffData: null, isStaffUser: false }),
}));

jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    permissions: [],
    rolePermissions: [],
    customGrants: [],
    isLoading: false,
    isError: false,
    refetch: jest.fn(),
  }),
}));

jest.mock("../ReservationToggle", () => ({
  __esModule: true,
  default: () => null,
  useReservationStatus: () => ({
    enabled: true,
    loading: false,
    setEnabled: jest.fn(),
  }),
}));

import { reservationAPI } from "@/api/reservations";
import { setInstanceForTests } from "@/hooks/useInstance";
import ReservationManager from "../ReservationManager";

function row(overrides: Record<string, unknown>) {
  const at = new Date(Date.now() - 25 * 60_000).toISOString();
  return {
    id: 7,
    business_id: 48,
    customer_name: "Ana",
    customer_phone: "5551234567",
    party_size: 2,
    reservation_time: at,
    duration: 90,
    status: "confirmed",
    created_at: at,
    updated_at: at,
    ...overrides,
  };
}

async function openForm(user: ReturnType<typeof userEvent.setup>) {
  render(<ReservationManager businessId={48} />);
  await user.click(await screen.findByTestId("reservation-create-button"));
  await screen.findByTestId("reservation-form-modal-create");
  await user.type(screen.getByLabelText(/^Name/), "Phone Guest");
  await user.type(
    screen.getByTestId("reservation-customer-phone"),
    "5551234567",
  );
}

async function bookTomorrowAt(
  user: ReturnType<typeof userEvent.setup>,
  hhmm: string,
) {
  const tomorrow = new Date(Date.now() + 24 * 60 * 60_000)
    .toISOString()
    .slice(0, 10);
  await openForm(user);
  await act(async () => {
    fireEvent.change(screen.getByLabelText(/Date and time/i), {
      target: { value: `${tomorrow}T${hhmm}` },
    });
  });
  await user.click(screen.getByRole("button", { name: "Create" }));
  return tomorrow;
}

async function openMenu(user: ReturnType<typeof userEvent.setup>) {
  render(<ReservationManager businessId={48} />);
  await user.click(await screen.findByTestId("reservation-actions-7"));
  await screen.findByRole("menuitem", { name: "Edit" });
}

describe("ReservationManager staff flow", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    setInstanceForTests({ features: { email: true } } as never);
    mockRows = [];
  });

  // 00:30 belongs to the evening before at venues open past midnight, and
  // 20:00 to the second service of the day.
  it.each(["20:00", "00:30"])(
    "sends a %s booking to the server instead of judging the hours itself",
    async (hhmm) => {
      const user = userEvent.setup();
      const date = await bookTomorrowAt(user, hhmm);
      await waitFor(() => expect(mockCreate).toHaveBeenCalled());
      expect(mockCreate.mock.calls[0][1].reservation_time).toBe(
        `${date}T${hhmm}:00.000Z`,
      );
      expect(toast.error).not.toHaveBeenCalled();
    },
  );

  it("suggests a time on the next date that is really open", async () => {
    const day = (offset: number) =>
      new Date(Date.now() + offset * 24 * 60 * 60_000).toISOString().slice(0, 10);
    mockSpecialDates = [0, 1, 2].map((offset) => ({
      exception_date: day(offset),
      is_closed: true,
    }));
    try {
      await openForm(userEvent.setup());
      expect(
        (screen.getByLabelText(/Date and time/i) as HTMLInputElement).value,
      ).toBe(`${day(3)}T12:00`);
    } finally {
      mockSpecialDates = [];
    }
  });

  it("shows the server's reason when the time does not fit the hours", async () => {
    mockCreate.mockRejectedValueOnce({
      response: {
        status: 400,
        data: { error: "raw", code: "reservation_outside_hours" },
      },
    });
    const user = userEvent.setup();
    await bookTomorrowAt(user, "16:00");
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "That time is outside operating hours or too close to closing.",
      ),
    );
    expect(toast.success).not.toHaveBeenCalled();
  });

  it("says a new booking only got a waitlist place", async () => {
    mockCreate.mockResolvedValueOnce({ id: 1, status: "waitlist" });
    const user = userEvent.setup();
    await bookTomorrowAt(user, "20:00");
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        expect.stringContaining("toasts.createdWaitlist"),
        expect.objectContaining({ duration: expect.any(Number) }),
      ),
    );
    expect(toast.success).not.toHaveBeenCalled();
  });

  it("says an edit moved the booking to the waitlist", async () => {
    mockRows = [row({})];
    mockUpdate.mockResolvedValueOnce({ id: 7, status: "waitlist" });
    const user = userEvent.setup();
    await openMenu(user);
    await user.click(screen.getByRole("menuitem", { name: "Edit" }));
    const name = await screen.findByLabelText(/^Name/);
    await user.type(name, "!");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        expect.stringContaining("toasts.updatedWaitlist"),
        expect.anything(),
      ),
    );
    expect(toast.success).not.toHaveBeenCalled();
  });

  it.each([
    ["waitlist", mockPromote, mockAssign],
    ["pending", mockAssign, mockPromote],
  ])("gives a %s party a table", async (status, used, unused) => {
    mockRows = [row({ status })];
    const user = userEvent.setup();
    render(<ReservationManager businessId={48} />);
    await screen.findByTestId("reservation-actions-7");
    await user.click(
      screen.getAllByRole("button", { name: /^View Ana/ })[0],
    );
    const drawer = await screen.findByRole("dialog");
    await user.click(
      await within(drawer).findByRole("button", { name: "Table 5 (4)" }),
    );
    await waitFor(() =>
      expect(used).toHaveBeenCalledWith(
        48,
        7,
        expect.objectContaining({ table_id: 5 }),
      ),
    );
    expect(unused).not.toHaveBeenCalled();
  });

  it("says an edit gave a waitlisted party its table", async () => {
    mockRows = [row({ status: "waitlist" })];
    mockUpdate.mockResolvedValueOnce({ id: 7, status: "confirmed" });
    const user = userEvent.setup();
    await openMenu(user);
    await user.click(screen.getByRole("menuitem", { name: "Edit" }));
    await user.type(await screen.findByLabelText(/^Name/), "!");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith(
        expect.stringContaining("toasts.waitlistPromoted"),
      ),
    );
  });

  describe("with a booking open", () => {
    const tomorrow = new Date(Date.now() + 24 * 60 * 60_000).toISOString();
    const open = async () => {
      mockRows = [row({ reservation_time: tomorrow })];
      render(<ReservationManager businessId={48} />);
      await screen.findByTestId("reservation-actions-7");
      await userEvent
        .setup()
        .click(screen.getAllByRole("button", { name: /^View Ana/ })[0]);
      const drawer = await screen.findByRole("dialog");
      expect(drawer.querySelector('[data-status-kind="reservation"]')).toHaveTextContent(
        /confirmed/i,
      );
      return drawer;
    };

    it("shows that the guest cancelled, or somebody else changed it", async () => {
      const drawer = await open();
      mockRows = [row({ reservation_time: tomorrow, status: "cancelled" })];
      act(() =>
        mockLive.onEvent({
          type: "reservation.updated",
          data: { id: 7, status: "cancelled" },
        }),
      );
      await waitFor(
        () =>
          expect(drawer.querySelector('[data-status-kind="reservation"]')).toHaveTextContent(
            /cancelled/i,
          ),
        { timeout: 4000 },
      );
    });

    it("catches up after the connection was lost", async () => {
      const drawer = await open();
      mockRows = [row({ reservation_time: tomorrow, status: "seated" })];
      act(() => mockLive.onReconnect());
      await waitFor(() =>
        expect(drawer.querySelector('[data-status-kind="reservation"]')).toHaveTextContent(
          /seated/i,
        ),
      );
    });

    it("leaves the open booking alone when another one changes", async () => {
      await open();
      const loads = (reservationAPI.getReservation as jest.Mock).mock.calls
        .length;
      const lists = (reservationAPI.getStats as jest.Mock).mock.calls.length;
      act(() => mockLive.onReconnect());
      await waitFor(() =>
        expect(
          (reservationAPI.getReservation as jest.Mock).mock.calls.length,
        ).toBe(loads + 1),
      );
      act(() =>
        mockLive.onEvent({ type: "reservation.updated", data: { id: 8 } }),
      );
      await waitFor(
        () =>
          expect(
            (reservationAPI.getStats as jest.Mock).mock.calls.length,
          ).toBeGreaterThan(lists + 1),
        { timeout: 4000 },
      );
      expect(
        (reservationAPI.getReservation as jest.Mock).mock.calls.length,
      ).toBe(loads + 1);
    });
  });

  it("reloads the open booking when it left the waitlist elsewhere", async () => {
    mockRows = [row({ status: "waitlist" })];
    mockPromote.mockRejectedValueOnce({
      response: {
        status: 409,
        data: { error: "raw", code: "reservation_status_conflict" },
      },
    });
    const user = userEvent.setup();
    render(<ReservationManager businessId={48} />);
    await screen.findByTestId("reservation-actions-7");
    await user.click(
      screen.getAllByRole("button", { name: /^View Ana/ })[0],
    );
    const drawer = await screen.findByRole("dialog");
    const table = await within(drawer).findByRole("button", {
      name: "Table 5 (4)",
    });
    (reservationAPI.getReservation as jest.Mock).mockClear();
    await user.click(table);
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "This reservation was just updated elsewhere. Refresh and try again.",
      ),
    );
    await waitFor(
      () => expect(reservationAPI.getReservation).toHaveBeenCalledWith(48, 7),
      { timeout: 5000 },
    );
  });

  it("seats a party that arrives after the automatic no-show", async () => {
    mockRows = [row({ status: "no_show" })];
    const user = userEvent.setup();
    await openMenu(user);
    expect(
      screen.queryByRole("menuitem", { name: "Cancel booking" }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("menuitem", { name: "Mark seated" }));
    await waitFor(() => expect(mockCheckIn).toHaveBeenCalledWith(48, 7));
  });

  it("says what to do when that party's table was given away", async () => {
    mockRows = [row({ status: "no_show" })];
    mockCheckIn.mockRejectedValueOnce({
      response: {
        status: 409,
        data: { error: "raw", code: "reservation_slot_unavailable" },
      },
    });
    const user = userEvent.setup();
    await openMenu(user);
    await user.click(screen.getByRole("menuitem", { name: "Mark seated" }));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        expect.stringContaining("toasts.seatNoTable"),
        expect.anything(),
      ),
    );
  });

  it("does not offer to cancel a finished visit", async () => {
    mockRows = [row({ status: "completed" })];
    const user = userEvent.setup();
    await openMenu(user);
    expect(
      screen.queryByRole("menuitem", { name: "Cancel booking" }),
    ).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(
      screen.getAllByRole("button", { name: /^View Ana/ })[0],
    );
    const drawer = await screen.findByRole("dialog");
    expect(
      within(drawer).queryByRole("button", { name: /^Cancel booking/ }),
    ).not.toBeInTheDocument();
  });

  it("offers an open booking only tables that are free, and names who made it", async () => {
    mockRows = [
      row({
        status: "waitlist",
        source: "staff:12",
        reservation_time: new Date(Date.now() + 60 * 60_000).toISOString(),
        status_history: [
          { id: 1, status: "waitlist", changed_by: "owner:0x8f3a", created_at: new Date().toISOString() },
        ],
      }),
    ];
    const option = { capacity: 4, reservation_available: true, requires_occupancy_override: false };
    (reservationAPI.getTableOptions as jest.Mock).mockResolvedValueOnce({
      tables: [
        { ...option, id: 5, name: "Table 5", recommended: false },
        { ...option, id: 6, name: "Table 6", recommended: true },
      ],
    });
    const user = userEvent.setup();
    render(<ReservationManager businessId={48} />);
    await user.click((await screen.findAllByRole("button", { name: /^View Ana/ }))[0]);
    const drawer = await screen.findByRole("dialog");
    expect(
      await within(drawer).findByRole("button", { name: "Table 6 (4)" }),
    ).toBeInTheDocument();
    expect(
      within(drawer).queryByRole("button", { name: "Table 5 (4)" }),
    ).not.toBeInTheDocument();
    expect(reservationAPI.getTableOptions).toHaveBeenCalledWith(
      48,
      expect.objectContaining({ partySize: 2, duration: 90, excludeReservationId: 7 }),
    );
    expect(within(drawer).queryByText(/staff:12|0x8f3a/)).not.toBeInTheDocument();
  });
});
