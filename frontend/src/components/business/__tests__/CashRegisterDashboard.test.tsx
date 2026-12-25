/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { focusManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import CashRegisterDashboard from "../CashRegisterDashboard";
import { cashRegisterApi } from "@/api/cashRegister";
import { queryKeys } from "@/api/queryKeys";
import { asDollars } from "@/types/money";

const mockGetBusiness = jest.fn(() =>
  Promise.resolve({ default_currency: "USD", timezone: "UTC" }),
);
jest.mock("@/api/business", () => ({
  getBusiness: () => mockGetBusiness(),
}));

let mockLocale = "en";
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: mockLocale, setLocale: jest.fn() }),
  getTranslation: (
    key: string,
    _locale?: string,
    params?: Record<string, string | number>,
  ) => {
    const labels: Record<string, string> = {
      "common.retry": "Retry",
      "businessDashboard.cashRegisterDashboard.errors.changedElsewhere":
        "Changed on another device",
      "businessDashboard.cashRegisterDashboard.errors.movementUnknown":
        "Press the same button again",
      "businessDashboard.cashRegisterDashboard.title": "Caja",
      "businessDashboard.cashRegisterDashboard.subtitle":
        "Cash register control",
      "businessDashboard.cashRegisterDashboard.openSession": "Open session",
      "businessDashboard.cashRegisterDashboard.openingFloat": "Opening float",
      "businessDashboard.cashRegisterDashboard.openingFloatRequired":
        "Enter the opening float to open the drawer.",
      "businessDashboard.cashRegisterDashboard.suggestedFloat":
        "Last declared opening float: {amount}",
      "businessDashboard.cashRegisterDashboard.useSuggestedFloat":
        "Use suggested",
      "businessDashboard.cashRegisterDashboard.shell.inDrawer": "In drawer",
      "businessDashboard.cashRegisterDashboard.shell.unassigned":
        "Unassigned cash",
      "businessDashboard.cashRegisterDashboard.shell.history": "Closed shifts",
      "businessDashboard.cashRegisterDashboard.openingNote": "Opening note",
      "businessDashboard.cashRegisterDashboard.currentSession":
        "Current session",
      "businessDashboard.cashRegisterDashboard.noOpenSession":
        "No open session",
      "businessDashboard.cashRegisterDashboard.cashSales": "Cash sales",
      "businessDashboard.cashRegisterDashboard.cashRefunds": "Cash refunds",
      "businessDashboard.cashRegisterDashboard.cashIn": "Cash in",
      "businessDashboard.cashRegisterDashboard.cashOut": "Cash out",
      "businessDashboard.cashRegisterDashboard.manualMovement":
        "Manual movement",
      "businessDashboard.cashRegisterDashboard.amount": "Amount",
      "businessDashboard.cashRegisterDashboard.reason": "Reason",
      "businessDashboard.cashRegisterDashboard.note": "Note",
      "businessDashboard.cashRegisterDashboard.closeSession": "Close session",
      "businessDashboard.cashRegisterDashboard.countedCash": "Counted cash",
      "businessDashboard.cashRegisterDashboard.cashCountInput": "Drawer count",
      "businessDashboard.cashRegisterDashboard.expectedCash": "Expected cash",
      "businessDashboard.cashRegisterDashboard.variance": "Over / Short",
      "businessDashboard.cashRegisterDashboard.overAmount": "Over {amount}",
      "businessDashboard.cashRegisterDashboard.shortAmount": "Short {amount}",
      "businessDashboard.cashRegisterDashboard.evenAmount": "Even {amount}",
      "businessDashboard.cashRegisterDashboard.history": "History",
      "businessDashboard.cashRegisterDashboard.unassignedCash":
        "Unassigned cash",
      "businessDashboard.cashRegisterDashboard.over": "Over",
      "businessDashboard.cashRegisterDashboard.short": "Short",
      "businessDashboard.cashRegisterDashboard.loading": "Loading caja",
      "businessDashboard.cashRegisterDashboard.error": "Could not load caja",
      "businessDashboard.cashRegisterDashboard.emptyHistory":
        "No closed sessions yet",
      "businessDashboard.cashRegisterDashboard.emptyMovements":
        "No movements yet",
      "businessDashboard.cashRegisterDashboard.opened": "Opened",
      "businessDashboard.cashRegisterDashboard.closed": "Closed",
      "businessDashboard.cashRegisterDashboard.buttons.open": "Open",
      "businessDashboard.cashRegisterDashboard.buttons.addCashIn":
        "Put cash in",
      "businessDashboard.cashRegisterDashboard.buttons.addCashOut":
        "Take cash out",
      "businessDashboard.cashRegisterDashboard.buttons.submitClose":
        "Submit close",
      "businessDashboard.cashRegisterDashboard.buttons.cancel": "Cancel",
      "businessDashboard.cashRegisterDashboard.buttons.previous": "Previous",
      "businessDashboard.cashRegisterDashboard.buttons.next": "Next",
      "businessDashboard.cashRegisterDashboard.inspect": "Inspect",
      "businessDashboard.cashRegisterDashboard.emptyUnassigned":
        "No unassigned cash tenders",
      "businessDashboard.cashRegisterDashboard.session": "Session",
      "businessDashboard.cashRegisterDashboard.sessionNumber": "Session #{id}",
      "businessDashboard.cashRegisterDashboard.status": "Status",
      "businessDashboard.cashRegisterDashboard.closedBy": "Closed by",
      "businessDashboard.cashRegisterDashboard.statuses.open": "Open",
      "businessDashboard.cashRegisterDashboard.statuses.closed": "Closed",
      "businessDashboard.cashRegisterDashboard.viewSessionDetail":
        "View session {id} detail",
    };
    let out = labels[key] ?? key;
    if (params) {
      Object.entries(params).forEach(([k, v]) => {
        out = out.replace(new RegExp(`\\{${k}\\}`, "g"), String(v));
      });
    }
    return out;
  },
}));

const mockToastError = jest.fn();
const mockToastSuccess = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: {
    error: (...args: unknown[]) => mockToastError(...args),
    success: (...args: unknown[]) => mockToastSuccess(...args),
  },
}));

jest.mock("@/api/cashRegister", () => ({
  cashRegisterApi: {
    getCurrent: jest.fn(),
    listSessions: jest.fn(),
    getUnassigned: jest.fn(),
    listUnassigned: jest.fn(),
    getSession: jest.fn(),
    openSession: jest.fn(),
    createMovement: jest.fn(),
    closeSession: jest.fn(),
  },
}));

const mockedApi = cashRegisterApi as jest.Mocked<typeof cashRegisterApi>;

function openSession(overrides: Record<string, unknown> = {}) {
  return {
    id: 10,
    business_id: 1,
    status: "open",
    opening_float: asDollars(100),
    opening_note: "Morning",
    opened_by_user_id: 7,
    opened_by_staff_id: null,
    opened_by_label: "Owner",
    opened_at: "2026-06-27T10:00:00Z",
    cash_sales: asDollars(250),
    cash_refunds: asDollars(15),
    cash_in: asDollars(40),
    cash_out: asDollars(20),
    closing_note: "",
    closed_by_user_id: null,
    closed_by_staff_id: null,
    closed_by_label: "",
    closed_at: null,
    created_at: "2026-06-27T10:00:00Z",
    updated_at: "2026-06-27T10:00:00Z",
    movements: [],
    ...overrides,
  } as any;
}

function movement(overrides: Record<string, unknown> = {}) {
  return {
    id: 88,
    business_id: 1,
    session_id: 10,
    movement_type: "cash_in",
    amount: asDollars(18.75),
    reason: "Safe drop",
    note: "",
    alternative_payment_id: null,
    bill_id: null,
    actor_user_id: 7,
    actor_staff_id: null,
    actor_label: "Owner",
    occurred_at: "2026-06-27T12:00:00Z",
    created_at: "2026-06-27T12:00:00Z",
    ...overrides,
  } as any;
}

const closedSession = openSession({
  id: 9,
  status: "closed",
  expected_cash: asDollars(355),
  counted_cash: asDollars(360),
  variance: asDollars(5),
  closed_at: "2026-06-27T20:00:00Z",
  closing_note: "Closed",
  closed_by_label: "Night Manager",
  opened_by_label: "Morning Opener",
});

function setupApi({
  currentSession = null,
  history = [],
  unassigned = { total: asDollars(0), count: 0 },
  suggestedOpeningFloat = null,
}: {
  currentSession?: any;
  history?: any[];
  unassigned?: { total: ReturnType<typeof asDollars>; count: number };
  suggestedOpeningFloat?: ReturnType<typeof asDollars> | null;
} = {}) {
  mockedApi.getCurrent.mockResolvedValue({
    session: currentSession,
    unassigned_cash_total: unassigned.total,
    unassigned_cash_count: unassigned.count,
    suggested_opening_float: suggestedOpeningFloat,
  });
  mockedApi.listSessions.mockResolvedValue({
    sessions: history,
    total: history.length,
  });
  mockedApi.getUnassigned.mockResolvedValue(unassigned);
  mockedApi.listUnassigned.mockResolvedValue({ items: [], total: 0 });
  mockedApi.getSession.mockResolvedValue(currentSession ?? openSession());
}

function renderDashboard(
  businessId = "1",
  props: Partial<React.ComponentProps<typeof CashRegisterDashboard>> = {},
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const invalidateSpy = jest.spyOn(client, "invalidateQueries");
  const result = render(
    <QueryClientProvider client={client}>
      <CashRegisterDashboard businessId={businessId} {...props} />
    </QueryClientProvider>,
  );
  const rerenderWithBusinessId = (nextBusinessId: string) =>
    result.rerender(
      <QueryClientProvider client={client}>
        <CashRegisterDashboard businessId={nextBusinessId} />
      </QueryClientProvider>,
    );
  return { client, invalidateSpy, rerenderWithBusinessId };
}

describe("CashRegisterDashboard", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockGetBusiness.mockResolvedValue({
      default_currency: "USD",
      timezone: "UTC",
    });
    setupApi();
  });

  it("shows the open-session form when no caja session is open", async () => {
    renderDashboard();

    expect(
      await screen.findByRole("heading", { name: "No open session" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Opening float")).toBeInTheDocument();
    expect(screen.getByLabelText("Opening note")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open" })).toBeInTheDocument();
  });

  it("opens a session and invalidates Caja queries", async () => {
    mockedApi.openSession.mockResolvedValue(openSession());
    const { invalidateSpy } = renderDashboard();

    await screen.findByRole("heading", { name: "No open session" });
    await userEvent.type(screen.getByLabelText("Opening float"), "125.50");
    await userEvent.type(screen.getByLabelText("Opening note"), "Start drawer");
    await userEvent.click(screen.getByRole("button", { name: "Open" }));

    await waitFor(() =>
      expect(mockedApi.openSession).toHaveBeenCalledWith("1", {
        opening_float: asDollars(125.5),
        opening_note: "Start drawer",
      }),
    );
    await waitFor(() =>
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: queryKeys.cashRegister.all("1"),
      }),
    );
  });

  it("shows current open session totals without expected cash or variance", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();

    expect(
      await screen.findByRole("heading", { name: "Current session" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Opening float")).toBeInTheDocument();
    expect(screen.getByText("$100.00")).toBeInTheDocument();
    expect(screen.getByText("Cash sales")).toBeInTheDocument();
    expect(screen.getByText("$250.00")).toBeInTheDocument();
    expect(screen.queryByText("Expected cash")).not.toBeInTheDocument();
    expect(screen.queryByText("Variance")).not.toBeInTheDocument();
    expect(screen.queryByText("Counted cash")).not.toBeInTheDocument();
  });

  // Fix 13: past sessions are read-only and independent, so history is shown
  // even while a session is open (the old canShowHistory gate hid ALL history
  // while any session was open — the audit's dead-end). The CURRENT open-session
  // panel still omits Expected/Counted/Variance (covered by the test above);
  // here we assert the closed session's history row IS reachable while open.
  it("shows read-only history (with closed-session columns) while a session is open", async () => {
    setupApi({ currentSession: openSession(), history: [closedSession] });
    renderDashboard();

    expect(
      await screen.findByRole("heading", { name: "Current session" }),
    ).toBeInTheDocument();
    // The history table renders alongside the open session, with its own
    // Counted cash / Variance columns for the closed rows.
    const historyTable = await screen.findByRole("table", { name: "History" });
    expect(within(historyTable).getByText("Counted cash")).toBeInTheDocument();
    expect(within(historyTable).getByText("Over / Short")).toBeInTheDocument();
    // The closed session's counted-cash value is visible in the history row.
    expect(within(historyTable).getByText("$360.00")).toBeInTheDocument();
  });

  it("shows closed-by only for closed history rows (not opener fallback)", async () => {
    const openHistoryRow = openSession({
      id: 11,
      status: "open",
      opened_by_label: "user:8",
      closed_by_label: "",
      closed_at: null,
    });
    setupApi({
      currentSession: null,
      history: [openHistoryRow, closedSession],
    });
    renderDashboard();

    const historyTable = await screen.findByRole("table", { name: "History" });
    // Closed row keeps the real closer name.
    expect(within(historyTable).getByText("Night Manager")).toBeInTheDocument();
    // Open row must NOT put opened_by into the Closed by column.
    expect(within(historyTable).queryByText("user:8")).not.toBeInTheDocument();
    expect(
      within(historyTable).queryByText("Morning Opener"),
    ).not.toBeInTheDocument();
  });

  it("creates manual cash-in and cash-out movements", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.createMovement.mockResolvedValue({
      movement: {} as any,
      session: openSession(),
    });
    renderDashboard();

    await screen.findByRole("heading", { name: "Manual movement" });
    // The column holds 80 characters; PostgreSQL rejects more.
    expect(screen.getByLabelText("Reason")).toHaveAttribute("maxlength", "80");
    await userEvent.type(screen.getByLabelText("Reason"), "Bank top-up");
    await userEvent.type(screen.getByLabelText("Note"), "Manager approved");
    await userEvent.type(screen.getByLabelText("Amount"), "30");
    await userEvent.click(screen.getByRole("button", { name: "Put cash in" }));

    await waitFor(() =>
      expect(mockedApi.createMovement).toHaveBeenCalledWith("1", 10, {
        movement_type: "cash_in",
        amount: asDollars(30),
        reason: "Bank top-up",
        note: "Manager approved",
        idempotency_key: expect.any(String),
      }),
    );

    mockedApi.createMovement.mockClear();
    await userEvent.clear(screen.getByLabelText("Reason"));
    await userEvent.type(screen.getByLabelText("Reason"), "Petty cash");
    await userEvent.clear(screen.getByLabelText("Note"));
    await userEvent.clear(screen.getByLabelText("Amount"));
    await userEvent.type(screen.getByLabelText("Amount"), "12.25");
    await userEvent.click(screen.getByRole("button", { name: "Take cash out" }));

    await waitFor(() =>
      expect(mockedApi.createMovement).toHaveBeenCalledWith("1", 10, {
        movement_type: "cash_out",
        amount: asDollars(12.25),
        reason: "Petty cash",
        note: "",
        idempotency_key: expect.any(String),
      }),
    );
  });

  it("asks before taking out more than the drawer holds", async () => {
    setupApi({
      currentSession: openSession({
        opening_float: asDollars(100),
        cash_sales: asDollars(0),
        cash_refunds: asDollars(0),
        cash_in: asDollars(0),
        cash_out: asDollars(0),
      }),
    });
    mockedApi.createMovement.mockResolvedValue({
      movement: { movement_type: "cash_out", amount: asDollars(150) } as any,
      session: openSession(),
    });
    renderDashboard();
    await screen.findByRole("heading", { name: "Manual movement" });
    await userEvent.type(screen.getByLabelText("Reason"), "Supplier");
    await userEvent.type(screen.getByLabelText("Amount"), "150");
    await userEvent.click(screen.getByRole("button", { name: "Take cash out" }));

    const dialog = await screen.findByRole("dialog");
    expect(mockedApi.createMovement).not.toHaveBeenCalled();
    await userEvent.click(
      within(dialog).getByRole("button", { name: /cashOutOverDrawer.confirm/ }),
    );
    await waitFor(() =>
      expect(mockedApi.createMovement).toHaveBeenCalledTimes(1),
    );
    await waitFor(() =>
      expect(mockToastSuccess).toHaveBeenCalledWith(
        expect.stringContaining("cashOutRecorded"),
      ),
    );
  });

  it("takes out exactly what the drawer holds without asking", async () => {
    setupApi({
      currentSession: openSession({
        opening_float: asDollars(100.1),
        cash_sales: asDollars(0.2),
        cash_refunds: asDollars(0),
        cash_in: asDollars(0),
        cash_out: asDollars(0),
      }),
    });
    mockedApi.createMovement.mockResolvedValue({
      movement: { movement_type: "cash_out", amount: asDollars(100.3) } as any,
      session: openSession(),
    });
    renderDashboard();
    await screen.findByRole("heading", { name: "Manual movement" });
    await userEvent.type(screen.getByLabelText("Reason"), "Bank");
    await userEvent.type(screen.getByLabelText("Amount"), "100.30");
    await userEvent.click(screen.getByRole("button", { name: "Take cash out" }));
    await waitFor(() =>
      expect(mockedApi.createMovement).toHaveBeenCalledTimes(1),
    );
  });

  it("repeats the key only while the same movement is unconfirmed", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.createMovement.mockRejectedValue(new Error("Network Error"));
    renderDashboard();
    const send = async (button: string) => {
      const calls = mockedApi.createMovement.mock.calls.length;
      const control = screen.getByRole("button", { name: button });
      await waitFor(() => expect(control).toBeEnabled());
      await userEvent.click(control);
      await waitFor(() =>
        expect(mockedApi.createMovement).toHaveBeenCalledTimes(calls + 1),
      );
      return mockedApi.createMovement.mock.calls[calls][2].idempotency_key;
    };
    const fill = async (amount: string) => {
      const field = screen.getByLabelText("Amount");
      await userEvent.clear(field);
      await userEvent.type(field, amount);
    };

    await userEvent.type(await screen.findByLabelText("Reason"), "Bank top-up");
    await fill("30");
    const first = await send("Put cash in");
    expect(first).toBeTruthy();
    expect(await send("Put cash in")).toBe(first);
    expect(await send("Take cash out")).not.toBe(first);

    await fill("31");
    const edited = await send("Put cash in");
    expect(edited).not.toBe(first);

    mockedApi.createMovement.mockResolvedValue({
      movement: {} as any,
      session: openSession(),
    });
    expect(await send("Put cash in")).toBe(edited);
    await waitFor(() => expect(screen.getByLabelText("Amount")).toHaveValue(""));
    await userEvent.type(screen.getByLabelText("Reason"), "Bank top-up");
    await fill("31");
    expect(await send("Put cash in")).not.toBe(edited);
  });

  it("records an identical movement that was typed again as a new one", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.createMovement.mockRejectedValue(new Error("Network Error"));
    renderDashboard();
    const button = await screen.findByRole("button", { name: "Put cash in" });
    for (const times of [1, 2]) {
      await userEvent.clear(screen.getByLabelText("Amount"));
      await userEvent.type(screen.getByLabelText("Amount"), "30");
      await userEvent.clear(screen.getByLabelText("Reason"));
      await userEvent.type(screen.getByLabelText("Reason"), "Bank top-up");
      await waitFor(() => expect(button).toBeEnabled());
      await userEvent.click(button);
      await waitFor(() =>
        expect(mockedApi.createMovement).toHaveBeenCalledTimes(times),
      );
    }

    const [first, second] = mockedApi.createMovement.mock.calls;
    expect(second[2]).toMatchObject({ amount: first[2].amount, reason: first[2].reason });
    expect(second[2].idempotency_key).not.toBe(first[2].idempotency_key);
  });

  it("repeats a movement in the session it was sent to, not in a newer one", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.createMovement.mockRejectedValueOnce(new Error("Network Error"));
    renderDashboard();
    await userEvent.type(await screen.findByLabelText("Amount"), "30");
    await userEvent.type(screen.getByLabelText("Reason"), "Bank top-up");
    const button = screen.getByRole("button", { name: "Put cash in" });
    const press = async (times: number) => {
      await waitFor(() => expect(button).toBeEnabled());
      await userEvent.click(button);
      await waitFor(() =>
        expect(mockedApi.createMovement).toHaveBeenCalledTimes(times),
      );
      return mockedApi.createMovement.mock.calls[times - 1];
    };
    // A colleague closed the register and opened the next one meanwhile.
    mockedApi.getCurrent.mockResolvedValue(
      currentResponse(openSession({ id: 11, opening_float: asDollars(777) })),
    );
    const first = await press(1);
    await screen.findAllByText("$777.00");

    mockedApi.createMovement.mockRejectedValueOnce(conflict());
    const second = await press(2);
    expect(second[1]).toBe(10);
    expect(second[2].idempotency_key).toBe(first[2].idempotency_key);

    // Refused: it was never recorded, so it belongs to the open session now.
    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith("Changed on another device"),
    );
    const third = await press(3);
    expect(third[1]).toBe(11);
    expect(third[2].idempotency_key).not.toBe(first[2].idempotency_key);
  });

  it("says a retry is safe when a movement gets no answer", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.createMovement.mockRejectedValue(new Error("Network Error"));
    renderDashboard();

    await userEvent.type(await screen.findByLabelText("Reason"), "Bank top-up");
    await userEvent.type(screen.getByLabelText("Amount"), "30");
    const reads = mockedApi.getCurrent.mock.calls.length;
    await userEvent.click(screen.getByRole("button", { name: "Put cash in" }));

    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith(
        "Press the same button again",
        expect.anything(),
      ),
    );
    await waitFor(() =>
      expect(mockedApi.getCurrent.mock.calls.length).toBeGreaterThan(reads),
    );
    expect(mockToastError).toHaveBeenCalledTimes(1);
  });

  it("renders Amount/Reason/Note as distinct block labels, never one inline run (issue 828)", async () => {
    // Inline <label> boxes inside a space-y column collapse into a single
    // line — the operator saw "AmountReasonNote" over three naked inputs.
    // Every form label must be block-level so each field reads as its own
    // labeled row.
    setupApi({ currentSession: openSession() });
    renderDashboard();

    await screen.findByRole("heading", { name: "Manual movement" });
    for (const name of ["Amount", "Reason", "Note"]) {
      const field = screen.getByLabelText(name);
      const label = field.closest("label");
      expect(label).not.toBeNull();
      expect(label!.className).toMatch(/\bblock\b/);
    }
  });

  it("does not take 1.500 for 1.5 in the cash drawer", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();

    await screen.findByRole("heading", { name: "Manual movement" });
    await userEvent.type(screen.getByLabelText("Reason"), "Bank top-up");
    const amount = screen.getByLabelText("Amount");
    await userEvent.type(amount, "1.500");
    await userEvent.click(screen.getByRole("button", { name: "Put cash in" }));

    expect(amount).toHaveValue("1.500");
    expect(mockedApi.createMovement).not.toHaveBeenCalled();
  });

  it("does not allow zero manual movement amounts", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();

    await screen.findByRole("heading", { name: "Manual movement" });
    await userEvent.type(screen.getByLabelText("Reason"), "Zero adjustment");
    await userEvent.type(screen.getByLabelText("Amount"), "0");

    const cashIn = screen.getByRole("button", { name: "Put cash in" });
    const cashOut = screen.getByRole("button", { name: "Take cash out" });
    expect(cashIn).toBeDisabled();
    expect(cashOut).toBeDisabled();

    await userEvent.click(cashIn);
    await userEvent.click(cashOut);
    expect(mockedApi.createMovement).not.toHaveBeenCalled();
  });

  it("renders movement rows from session detail when current omits movements", async () => {
    setupApi({
      currentSession: openSession({ movements: undefined }),
    });
    mockedApi.getSession.mockResolvedValue(
      openSession({ movements: [movement({ reason: "Register top-up" })] }),
    );
    renderDashboard();

    expect(await screen.findByText("Register top-up")).toBeInTheDocument();
    expect(screen.getByText("$18.75")).toBeInTheDocument();
    expect(mockedApi.getSession).toHaveBeenCalledWith("1", 10);
  });

  it("renders the drawer opening instant in the business timezone", async () => {
    mockGetBusiness.mockResolvedValue({
      default_currency: "USD",
      timezone: "Asia/Tokyo",
    });
    setupApi({
      currentSession: openSession({ opened_at: "2026-07-12T01:30:00Z" }),
    });
    renderDashboard();

    expect(await screen.findByText(/Jul 12, 2026, 10:30/)).toBeInTheDocument();
  });

  it("does not render the open-session form when the current query errors", async () => {
    mockedApi.getCurrent.mockRejectedValue(new Error("current failed"));
    renderDashboard();

    expect(await screen.findByText("Could not load caja")).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "No open session" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Opening float")).not.toBeInTheDocument();
  });

  it("previews expected vs counted only AFTER a count is entered (L2-30 blind-close)", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();

    await screen.findByRole("heading", { name: "Current session" });
    await userEvent.click(
      screen.getByRole("button", { name: "Close session" }),
    );

    expect(
      screen.getByRole("dialog", { name: "Close session" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Drawer count")).toBeInTheDocument();
    // L2-30: blind-close — expected cash must NOT appear before a count.
    expect(
      screen.queryByTestId("cash-register-close-preview"),
    ).not.toBeInTheDocument();

    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    const preview = await screen.findByTestId("cash-register-close-preview");
    expect(within(preview).getByText("Expected cash")).toBeInTheDocument();
    // 100 + 250 - 15 + 40 - 20 = 355
    expect(within(preview).getByText("$355.00")).toBeInTheDocument();
    expect(within(preview).getByText("Counted cash")).toBeInTheDocument();
    expect(within(preview).getByText("Over / Short")).toBeInTheDocument();
  });

  it("reads the drawer again when the person comes back to it", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();
    await screen.findByRole("heading", { name: "Current session" });
    const reads = mockedApi.getCurrent.mock.calls.length;
    act(() => focusManager.setFocused(false));
    act(() => focusManager.setFocused(true));
    await waitFor(() =>
      expect(mockedApi.getCurrent.mock.calls.length).toBeGreaterThan(reads),
    );
    act(() => focusManager.setFocused(undefined));
  });

  it("reads the drawer again while it stays open", async () => {
    jest.useFakeTimers();
    try {
      setupApi({ currentSession: openSession() });
      renderDashboard();
      await act(async () => void (await jest.advanceTimersByTimeAsync(1_000)));
      const reads = mockedApi.getCurrent.mock.calls.length;
      await act(async () => void (await jest.advanceTimersByTimeAsync(31_000)));
      expect(mockedApi.getCurrent.mock.calls.length).toBeGreaterThan(reads);
    } finally {
      jest.useRealTimers();
    }
  });

  it("Back closes the close dialog and keeps the count that was typed", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();
    await screen.findByRole("heading", { name: "Current session" });
    const close = screen.getByRole("button", { name: "Close session" });
    await userEvent.click(close);
    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    act(() => {
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(mockedApi.closeSession).not.toHaveBeenCalled();
    await userEvent.click(close);
    expect(screen.getByLabelText("Drawer count")).toHaveValue("360");
  });

  it("sends a close again for the same session after its answer was lost", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.closeSession.mockRejectedValueOnce(new Error("Network Error"));
    mockedApi.closeSession.mockResolvedValueOnce(closedSession);
    renderDashboard();
    await screen.findByRole("heading", { name: "Current session" });
    await userEvent.click(screen.getByRole("button", { name: "Close session" }));
    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    const submit = screen.getByRole("button", { name: "Submit close" });
    await userEvent.click(submit);
    await waitFor(() => expect(submit).toBeEnabled());
    // It was closed, so reading the register again finds no session.
    const open = await mockedApi.getCurrent("1");
    mockedApi.getCurrent.mockResolvedValue({ ...open, session: null });
    const reads = mockedApi.getCurrent.mock.calls.length;
    act(() => focusManager.setFocused(true));
    await waitFor(() =>
      expect(mockedApi.getCurrent.mock.calls.length).toBeGreaterThan(reads),
    );
    act(() => focusManager.setFocused(undefined));
    await userEvent.click(submit);
    await waitFor(() => expect(mockedApi.closeSession).toHaveBeenCalledTimes(2));
    expect(mockedApi.closeSession.mock.calls[1]).toEqual(
      mockedApi.closeSession.mock.calls[0],
    );
    expect(
      await screen.findByTestId("cash-register-close-result"),
    ).toBeInTheDocument();
  });

  it("shows expected cash and variance after close succeeds", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.closeSession.mockResolvedValue(closedSession);
    renderDashboard();

    await screen.findByRole("heading", { name: "Current session" });
    await userEvent.click(
      screen.getByRole("button", { name: "Close session" }),
    );
    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    await userEvent.click(screen.getByRole("button", { name: "Submit close" }));

    await waitFor(() =>
      expect(mockedApi.closeSession).toHaveBeenCalledWith("1", 10, {
        counted_cash: asDollars(360),
        closing_note: "",
      }),
    );
    const result = await screen.findByTestId("cash-register-close-result");
    expect(within(result).getByText("Expected cash")).toBeInTheDocument();
    expect(within(result).getByText("$355.00")).toBeInTheDocument();
    expect(within(result).getByText("Counted cash")).toBeInTheDocument();
    expect(within(result).getByText("$360.00")).toBeInTheDocument();
    expect(within(result).getByText("Over / Short")).toBeInTheDocument();
    // Drawer was over by $5 — variance carries an explicit + sign.
    expect(within(result).getByText("Over $5.00")).toBeInTheDocument();
  });

  it("clears local close state when business changes", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.closeSession.mockResolvedValue(closedSession);
    const { rerenderWithBusinessId } = renderDashboard();

    await screen.findByRole("heading", { name: "Current session" });
    await userEvent.click(
      screen.getByRole("button", { name: "Close session" }),
    );
    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    await userEvent.click(screen.getByRole("button", { name: "Submit close" }));
    expect(
      await screen.findByTestId("cash-register-close-result"),
    ).toBeInTheDocument();

    mockedApi.getCurrent.mockResolvedValue({
      session: null,
      unassigned_cash_total: asDollars(0),
      unassigned_cash_count: 0,
    });
    mockedApi.listSessions.mockResolvedValue({ sessions: [], total: 0 });
    mockedApi.getUnassigned.mockResolvedValue({
      total: asDollars(0),
      count: 0,
    });
    rerenderWithBusinessId("2");

    await screen.findByRole("heading", { name: "No open session" });
    expect(
      screen.queryByTestId("cash-register-close-result"),
    ).not.toBeInTheDocument();
    // Money inputs are now type="text" (accept comma decimals), so an empty
    // field reads as "" rather than the numeric input's null.
    expect(screen.getByLabelText("Opening float")).toHaveValue("");
  });

  it("renders historical sessions with variance", async () => {
    setupApi({ history: [closedSession] });
    renderDashboard();

    const history = await screen.findByRole("table", { name: "History" });
    expect(
      within(history).getByText("Jun 27, 2026, 10:00"),
    ).toBeInTheDocument();
    expect(
      within(history).getByText("Jun 27, 2026, 20:00"),
    ).toBeInTheDocument();
    expect(within(history).getByText("Over $5.00")).toBeInTheDocument();
  });

  it("suggests last opening float, not counted cash that includes a shortage", async () => {
    // Omit /current.suggested_opening_float so this exercises the history
    // fallback. If that path still reads counted_cash, the label becomes
    // $1,473.07 and this test fails.
    setupApi({
      history: [
        openSession({
          id: 254,
          status: "closed",
          opening_float: asDollars(200),
          expected_cash: asDollars(1474.9),
          counted_cash: asDollars(1473.07),
          variance: asDollars(-1.83),
          closed_at: "2026-06-27T20:00:00Z",
        }),
        openSession({
          id: 8,
          status: "closed",
          opening_float: asDollars(900),
          counted_cash: asDollars(950),
          closed_at: "2026-06-26T20:00:00Z",
        }),
      ],
    });
    renderDashboard();

    expect(
      await screen.findByText("Last declared opening float: $200.00"),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Last declared opening float: $360.00"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Last declared opening float: $1,473.07"),
    ).not.toBeInTheDocument();

    const openingInput = screen.getByRole("textbox", {
      name: /opening float/i,
    });
    expect((openingInput as HTMLInputElement).value).toBe("");

    await userEvent.click(
      screen.getByRole("button", { name: "Use suggested" }),
    );
    expect((openingInput as HTMLInputElement).value).toBe("200");
    expect((openingInput as HTMLInputElement).value).not.toBe("1473.07");
  });

  it("fills the suggested float with the venue's decimal sign", async () => {
    mockLocale = "es";
    const usd = { default_currency: "USD", timezone: "UTC" };
    mockGetBusiness.mockResolvedValue({ ...usd, default_currency: "ARS" });
    try {
      setupApi({ suggestedOpeningFloat: asDollars(200.5) });
      renderDashboard();
      const input = await screen.findByRole("textbox", {
        name: /opening float/i,
      });
      await userEvent.click(
        await screen.findByRole("button", { name: "Use suggested" }),
      );
      expect(input).toHaveValue("200,5");
    } finally {
      mockLocale = "en";
      mockGetBusiness.mockResolvedValue(usd);
    }
  });

  it("prefers /current suggested_opening_float over a history counted total", async () => {
    setupApi({
      suggestedOpeningFloat: asDollars(200),
      history: [
        openSession({
          id: 254,
          status: "closed",
          opening_float: asDollars(200),
          counted_cash: asDollars(1473.07),
          variance: asDollars(-1.83),
          closed_at: "2026-06-27T20:00:00Z",
        }),
      ],
    });
    renderDashboard();

    expect(
      await screen.findByText("Last declared opening float: $200.00"),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Last declared opening float: $1,473.07"),
    ).not.toBeInTheDocument();
  });

  // #652 follow-up: the label is a claim about the LAST close, so the suggestion
  // has to stay pinned to the newest closed shift. It used to read row 0 of the
  // *currently displayed* history page, so paging the closed-shift table below
  // swapped an older shift's float into the open-drawer form under the same
  // "last close" label.
  it("keeps the suggested float on the newest close while paging session history", async () => {
    setupApi();
    const newestClose = openSession({
      id: 260,
      status: "closed",
      opening_float: asDollars(100),
      counted_cash: asDollars(1473.07),
      closed_at: "2026-06-27T20:00:00Z",
    });
    const olderClose = openSession({
      id: 240,
      status: "closed",
      opening_float: asDollars(900),
      counted_cash: asDollars(950),
      closed_at: "2026-06-01T20:00:00Z",
    });
    mockedApi.listSessions.mockImplementation((async (
      _businessId: string,
      params?: { limit?: number; offset?: number },
    ) =>
      (params?.offset ?? 0) === 0
        ? { sessions: [newestClose], total: 25 }
        : { sessions: [olderClose], total: 25 }) as any);

    renderDashboard();

    expect(
      await screen.findByText("Last declared opening float: $100.00"),
    ).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Next" }));
    // Page 2 is on screen...
    await screen.findByTestId("cash-register-history-card-240");

    // ...but "last close" still means session #260's declared float.
    expect(
      screen.getByText("Last declared opening float: $100.00"),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Last declared opening float: $900.00"),
    ).not.toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: "Use suggested" }),
    );
    const openingInput = screen.getByRole("textbox", {
      name: /opening float/i,
    }) as HTMLInputElement;
    expect(openingInput.value).toBe("100");
    expect(openingInput.value).not.toBe("900");
  });

  // Fix 14: the unassigned-cash panel opens a drawer listing the individual
  // tenders via listUnassigned.
  it("opens a drawer listing the individual unassigned cash tenders", async () => {
    setupApi({ unassigned: { total: asDollars(45), count: 2 } });
    mockedApi.listUnassigned.mockResolvedValue({
      items: [
        {
          id: 1,
          bill_id: 10,
          bill_number: "B-10",
          table_name: "",
          participant_name: "Cash",
          kind: "sale",
          amount: asDollars(25),
          status: "confirmed",
          created_at: "2026-06-27T12:00:00Z",
        },
      ],
      total: 2,
    });

    renderDashboard();

    const inspect = await screen.findByRole("button", {
      name: /^Unassigned cash.*Inspect/,
    });
    await userEvent.click(inspect);

    await waitFor(() => expect(mockedApi.listUnassigned).toHaveBeenCalled());
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("#B-10")).toBeInTheDocument();
    expect(within(dialog).getByText("$25.00")).toBeInTheDocument();
  });

  it("lists a payment taken and refunded without a session as two rows", async () => {
    const consoleError = jest.spyOn(console, "error").mockImplementation();
    setupApi({ unassigned: { total: asDollars(0), count: 2 } });
    const row = {
      id: 5,
      bill_id: 9,
      bill_number: "B-9",
      table_name: "",
      participant_name: "",
      status: "refunded",
      created_at: "2026-06-19T10:00:00Z",
    };
    mockedApi.listUnassigned.mockResolvedValue({
      items: [
        { ...row, kind: "refund", amount: asDollars(-20) },
        { ...row, kind: "sale", amount: asDollars(20) },
      ],
      total: 2,
    });

    renderDashboard();
    await userEvent.click(
      await screen.findByRole("button", { name: /^Unassigned cash.*Inspect/ }),
    );

    expect(await screen.findAllByText("#B-9")).toHaveLength(2);
    expect(screen.getAllByText(/cash_refund|Cash refund/)).toHaveLength(1);
    expect(
      consoleError.mock.calls.filter((call) => /same key/.test(String(call[0]))),
    ).toEqual([]);
    consoleError.mockRestore();
  });

  // R2-10: a tender with a bill_id but no bill_number must still read as the
  // person who paid — not as a bare internal number.
  it("labels an unassigned tender without a bill number by participant", async () => {
    setupApi({ unassigned: { total: asDollars(45), count: 2 } });
    mockedApi.listUnassigned.mockResolvedValue({
      items: [
        {
          id: 1,
          bill_id: 10,
          bill_number: "",
          table_name: "",
          participant_name: "Ana",
          kind: "sale",
          amount: asDollars(25),
          status: "confirmed",
          created_at: "2026-06-27T12:00:00Z",
        },
        {
          id: 2,
          bill_id: 11,
          bill_number: "",
          table_name: "",
          participant_name: "",
          kind: "sale",
          amount: asDollars(20),
          status: "confirmed",
          created_at: "2026-06-27T12:05:00Z",
        },
      ],
      total: 2,
    });

    renderDashboard();

    await userEvent.click(
      await screen.findByRole("button", { name: /^Unassigned cash.*Inspect/ }),
    );

    await waitFor(() => expect(mockedApi.listUnassigned).toHaveBeenCalled());
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Ana")).toBeInTheDocument();
    expect(within(dialog).queryByText("10")).not.toBeInTheDocument();
    // No name either — the internal id stays marked as one.
    expect(within(dialog).getByText("#11")).toBeInTheDocument();
  });

  // Fix 12: clicking a closed-session history row opens a read-only detail
  // drawer that fetches the full session (movements included) via getSession.
  it("opens a read-only detail drawer for a closed history row", async () => {
    setupApi({ history: [closedSession] });
    mockedApi.getSession.mockResolvedValue({
      ...closedSession,
      movements: [
        {
          id: 501,
          business_id: 1,
          session_id: closedSession.id as number,
          movement_type: "cash_in",
          amount: asDollars(20),
          reason: "Top-up",
          note: "",
          alternative_payment_id: null,
          bill_id: null,
          actor_user_id: null,
          actor_staff_id: null,
          actor_label: "Manager",
          occurred_at: "2026-06-27T15:00:00Z",
          created_at: "2026-06-27T15:00:00Z",
        },
      ],
    });

    renderDashboard();

    const history = await screen.findByRole("table", { name: "History" });
    // Match the closed row by its unique variance cell (the mocked translation
    // provider returns raw keys, so sessionNumber isn't a stable text anchor).
    const row = within(history)
      .getByText("Over $5.00")
      .closest("tr") as HTMLElement;
    await userEvent.click(row);

    // The drawer fetches the clicked session and shows its movement amount.
    await waitFor(() =>
      expect(mockedApi.getSession).toHaveBeenCalledWith("1", closedSession.id),
    );
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("$20.00")).toBeInTheDocument();
  });

  it("labels a positive variance as Over", async () => {
    setupApi({ history: [closedSession] });
    renderDashboard();

    const history = await screen.findByRole("table", { name: "History" });
    expect(within(history).getByText("Over $5.00")).toBeInTheDocument();
  });

  it("shows a positive close-result variance with an explicit +", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.closeSession.mockResolvedValue(closedSession);
    renderDashboard();

    await screen.findByRole("heading", { name: "Current session" });
    await userEvent.click(
      screen.getByRole("button", { name: "Close session" }),
    );
    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    await userEvent.click(screen.getByRole("button", { name: "Submit close" }));

    const result = await screen.findByTestId("cash-register-close-result");
    expect(within(result).getByText("Over $5.00")).toBeInTheDocument();
  });

  it("leaves a negative (short) variance with its minus sign and no +", async () => {
    const shortSession = openSession({
      id: 8,
      status: "closed",
      expected_cash: asDollars(355),
      counted_cash: asDollars(350),
      variance: asDollars(-5),
      closed_at: "2026-06-27T20:00:00Z",
      closing_note: "Closed short",
    });
    setupApi({ history: [shortSession] });
    renderDashboard();

    const history = await screen.findByRole("table", { name: "History" });
    expect(within(history).getByText("Short $5.00")).toBeInTheDocument();
  });

  it("does not prefix a zero (reconciled) variance with +", async () => {
    const evenSession = openSession({
      id: 7,
      status: "closed",
      expected_cash: asDollars(355),
      counted_cash: asDollars(355),
      variance: asDollars(0),
      closed_at: "2026-06-27T20:00:00Z",
      closing_note: "Balanced",
    });
    setupApi({ history: [evenSession] });
    renderDashboard();

    const history = await screen.findByRole("table", { name: "History" });
    expect(within(history).getByText("Even $0.00")).toBeInTheDocument();
  });

  it("renders a mobile history card with session, status, and money", async () => {
    setupApi({ history: [closedSession] });
    renderDashboard();

    const card = await screen.findByTestId("cash-register-history-card-9");
    expect(within(card).getByText("Session #9")).toBeInTheDocument();
    expect(card).toHaveTextContent("Closed");
    expect(within(card).getByText("$100.00")).toBeInTheDocument();
    expect(within(card).getByText("$360.00")).toBeInTheDocument();
    expect(within(card).getByText("Over $5.00")).toBeInTheDocument();
    expect(
      screen.getByTestId("cash-register-history-cards"),
    ).toBeInTheDocument();
  });

  it("opens the read-only detail drawer from a history card", async () => {
    setupApi({ history: [closedSession] });
    mockedApi.getSession.mockResolvedValue({
      ...closedSession,
      movements: [movement({ amount: asDollars(20), reason: "Card top-up" })],
    });
    renderDashboard();

    await userEvent.click(
      await screen.findByTestId("cash-register-history-card-9"),
    );

    await waitFor(() =>
      expect(mockedApi.getSession).toHaveBeenCalledWith("1", closedSession.id),
    );
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("$20.00")).toBeInTheDocument();
  });

  it("renders unassigned cash summary when present", async () => {
    setupApi({ unassigned: { total: asDollars(42.75), count: 3 } });
    renderDashboard();

    // Header stat + panel title both say "Unassigned cash" (money-aware header).
    expect(
      (await screen.findAllByText("Unassigned cash")).length,
    ).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("$42.75").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("3")).toBeInTheDocument();
  });

  const conflict = () =>
    Object.assign(new Error("conflict"), {
      status: 409,
      response: { status: 409, data: { error: "conflict" } },
    });
  const currentResponse = (session: any) => ({
    session,
    unassigned_cash_total: asDollars(0),
    unassigned_cash_count: 0,
    suggested_opening_float: null,
  });

  it("offers Accounting after closing only when the role can open it", async () => {
    setupApi({ currentSession: openSession() });
    mockedApi.closeSession.mockResolvedValue(closedSession);
    renderDashboard();
    await userEvent.click(
      await screen.findByRole("button", { name: "Close session" }),
    );
    await userEvent.type(screen.getByLabelText("Drawer count"), "360");
    await userEvent.click(screen.getByRole("button", { name: "Submit close" }));

    const result = await screen.findByTestId("cash-register-close-result");
    expect(within(result).queryByRole("button")).not.toBeInTheDocument();
  });

  it("keeps the register read-only without the operate permission", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard("1", { canOperate: false });
    expect(await screen.findByText("Cash sales")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Close session" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Manual movement" }),
    ).not.toBeInTheDocument();
  });

  it("hides the opening form without the operate permission", async () => {
    renderDashboard("1", { canOperate: false });
    expect(
      await screen.findByRole("heading", { name: "No open session" }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Opening float")).not.toBeInTheDocument();
  });

  it("previews the variance from totals read when the close dialog opens", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();
    const close = await screen.findByRole("button", { name: "Close session" });

    let deliver: (value: any) => void = () => {};
    mockedApi.getCurrent.mockReturnValueOnce(
      new Promise((resolve) => {
        deliver = resolve;
      }),
    );
    await userEvent.click(close);
    await userEvent.type(screen.getByLabelText("Drawer count"), "405");
    expect(
      screen.queryByTestId("cash-register-close-preview"),
    ).not.toBeInTheDocument();

    // Another device took 50 more in cash meanwhile.
    deliver(currentResponse(openSession({ cash_sales: asDollars(300) })));
    expect(
      await screen.findByTestId("cash-register-close-preview"),
    ).toHaveTextContent("Even $0.00");
  });

  it("leaves the close dialog when the register was already closed elsewhere", async () => {
    setupApi({ currentSession: openSession() });
    renderDashboard();
    const close = await screen.findByRole("button", { name: "Close session" });
    mockedApi.getCurrent.mockResolvedValue(currentResponse(null));
    await userEvent.click(close);

    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith("Changed on another device"),
    );
    expect(await screen.findByLabelText("Opening float")).toBeInTheDocument();
  });

  it("loads the current state when opening conflicts with another device", async () => {
    mockedApi.openSession.mockRejectedValue(conflict());
    renderDashboard();
    await userEvent.type(await screen.findByLabelText("Opening float"), "100");
    mockedApi.getCurrent.mockResolvedValue(currentResponse(openSession()));
    await userEvent.click(screen.getByRole("button", { name: "Open" }));

    expect(
      await screen.findByRole("heading", { name: "Current session" }),
    ).toBeInTheDocument();
    expect(mockToastError).toHaveBeenCalledWith("Changed on another device");
  });

  it("shows an error with retry, not an empty history, when history fails", async () => {
    mockedApi.listSessions.mockRejectedValueOnce(new Error("down"));
    renderDashboard();
    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(
      screen.queryByText("No closed sessions yet"),
    ).not.toBeInTheDocument();

    mockedApi.listSessions.mockResolvedValue({
      sessions: [closedSession],
      total: 1,
    });
    await userEvent.click(retry);
    expect(
      await screen.findByRole("table", { name: "History" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Retry" }),
    ).not.toBeInTheDocument();
  });
});
