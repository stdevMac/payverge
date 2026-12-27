/** @jest-environment jsdom */
// The first tables: one question creates them all, later ones get a free name,
// and a phone shows cards instead of a ten-column list.
import React from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockPermissions !== null }),
}));

let mockPermissions: string[] | null = null;
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: mockPermissions ?? [] }),
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("@/api/onboarding", () => ({
  getSetupStatus: jest.fn(() => Promise.reject(new Error("unknown"))),
  markQRPreviewed: jest.fn(() => Promise.resolve()),
}));

jest.mock("@/api/spaces", () => ({
  spacesApi: { list: jest.fn(() => Promise.resolve([])) },
  parseLayoutDocument: jest.fn(() => null),
}));

jest.mock("../tables/ServiceCallsQueue", () => ({
  __esModule: true,
  default: () => null,
}));

jest.mock("../tables/TableDetailModal", () => ({
  __esModule: true,
  default: ({ table }: { table: { name: string } }) => (
    <div data-testid="detail">{table.name}</div>
  ),
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getTablesWithStatus: jest.fn(),
    createTablesBulk: jest.fn(),
    createTableWithQR: jest.fn(),
  },
  getBusiness: jest.fn(() => Promise.resolve({ id: 1, default_currency: "USD" })),
}));

import toast from "react-hot-toast";
import { businessApi } from "@/api/business";
import TableManager from "../TableManager";

const api = businessApi as unknown as Record<string, jest.Mock>;
const table = (id: number, name: string) => ({
  id,
  business_id: 1,
  name,
  table_code: `CODE${id}`,
  capacity: 4,
  is_active: true,
});
const withStatus = (...names: string[]) => ({
  tables: names.map((name, i) => ({
    table: table(i + 1, name),
    status: "available",
    active_bills: [],
  })),
});

beforeEach(() => {
  jest.clearAllMocks();
  mockPermissions = null;
  api.getTablesWithStatus.mockResolvedValue({ tables: [] });
  api.createTablesBulk.mockImplementation((_id, { names }) =>
    Promise.resolve({
      created: names.map((name: string, i: number) => table(i + 1, name)),
      skipped: [],
    }),
  );
});

describe("first tables", () => {
  it("creates twelve tables in three taps", async () => {
    render(<TableManager businessId={1} />);
    expect(await screen.findByText("How many tables do you have?")).toBeInTheDocument();
    // Nothing to search, filter or print yet.
    expect(screen.queryAllByRole("tab")).toHaveLength(0);
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.queryByRole("button", { name: /print/i })).toBeNull();
    const more = screen.getByRole("button", { name: "One more table" });
    fireEvent.click(more);
    fireEvent.click(more);
    fireEvent.click(screen.getByRole("button", { name: "Create 12 tables" }));

    expect(await screen.findByText("Table 12")).toBeInTheDocument();
    expect(screen.getAllByRole("tab").length).toBeGreaterThan(0);
    expect(api.createTablesBulk).toHaveBeenCalledTimes(1);
    const [businessId, body] = api.createTablesBulk.mock.calls[0];
    expect(businessId).toBe(1);
    expect(body.capacity).toBe(4);
    expect(body.names).toHaveLength(12);
    expect(body.names[0]).toBe("Table 1");
    expect(toast.success).toHaveBeenCalledWith("12 tables are ready");
  });

  it("stays at the top, where the next step is, after creating tables", async () => {
    const focus = jest.spyOn(HTMLElement.prototype, "focus");
    render(
      <div data-dashboard-scroller="true" data-testid="scroller">
        <TableManager businessId={1} />
      </div>,
    );
    const create = await screen.findByRole("button", { name: "Create 10 tables" });
    const scroller = screen.getByTestId("scroller");
    scroller.scrollTop = 240;
    focus.mockClear();
    fireEvent.click(create);
    await screen.findByText("Table 10");
    await waitFor(() => expect(scroller.scrollTop).toBe(0));
    expect(focus).toHaveBeenCalledWith({ preventScroll: true });
    focus.mockRestore();
  });

  it("takes a typed number and Enter, within 1 to 100", async () => {
    const user = userEvent.setup();
    render(<TableManager businessId={1} />);
    const field = await screen.findByRole("spinbutton", { name: "Number of tables" });
    await user.clear(field);
    await user.type(field, "250{Enter}");
    await waitFor(() => expect(api.createTablesBulk).toHaveBeenCalledTimes(1));
    expect(api.createTablesBulk.mock.calls[0][1].names).toHaveLength(100);
  });

  it("keeps the question open after a failure, and a retry shows what exists", async () => {
    api.createTablesBulk
      .mockRejectedValueOnce(new Error("down"))
      .mockResolvedValueOnce({ created: [], skipped: ["Table 1", "Table 2"] });
    render(<TableManager businessId={1} />);
    fireEvent.click(await screen.findByRole("button", { name: "Create 10 tables" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/nothing is created twice/);
    api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1", "Table 2"));
    fireEvent.click(screen.getByRole("button", { name: "Create 10 tables" }));
    expect(await screen.findByText("Table 2")).toBeInTheDocument();
  });

  it("does not ask a role that cannot add tables", async () => {
    mockPermissions = ["tables:read"];
    render(<TableManager businessId={1} />);
    expect(await screen.findByText("No tables yet")).toBeInTheDocument();
    expect(screen.queryByRole("spinbutton")).toBeNull();
  });
});

describe("one more table", () => {
  const openDialog = async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Add table" }));
    return within(await screen.findByRole("dialog"));
  };

  it("suggests the next free name", async () => {
    api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1", "Table 2"));
    render(<TableManager businessId={1} />);
    await screen.findByText("Table 2");
    const dialog = await openDialog();
    expect(dialog.getByRole("textbox")).toHaveValue("Table 3");
    const seats = dialog.getByRole("spinbutton", { name: "Seats" });
    expect(seats).toHaveAttribute("aria-valuemax", "999");
  });

  it("has the suggested name ready to type over with a mouse", async () => {
    const matchMedia = window.matchMedia;
    window.matchMedia = ((query: string) => ({
      ...matchMedia(query),
      matches: query === "(hover: hover) and (pointer: fine)",
      addEventListener: jest.fn(),
      removeEventListener: jest.fn(),
    })) as typeof window.matchMedia;
    try {
      api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1"));
      render(<TableManager businessId={1} />);
      await screen.findByText("Table 1");
      const dialog = await openDialog();
      const name = dialog.getByRole<HTMLInputElement>("textbox");
      expect(name).toHaveFocus();
      expect([name.selectionStart, name.selectionEnd]).toEqual([0, "Table 2".length]);
    } finally {
      window.matchMedia = matchMedia;
    }
  });

  it("warns about a repeated name without blocking it", async () => {
    api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1", "Table 2"));
    api.createTableWithQR.mockResolvedValue(table(3, "table 1"));
    render(<TableManager businessId={1} />);
    await screen.findByText("Table 2");
    const dialog = await openDialog();
    const name = dialog.getByRole("textbox");
    fireEvent.change(name, { target: { value: "table 1" } });
    expect(dialog.getByRole("status")).toHaveTextContent("You already have a Table 1.");
    fireEvent.click(dialog.getByRole("button", { name: "Use table 3?" }));
    expect(name).toHaveValue("table 3");
    fireEvent.change(name, { target: { value: "table 1" } });
    fireEvent.click(dialog.getByRole("button", { name: "Add table" }));
    await waitFor(() =>
      expect(api.createTableWithQR).toHaveBeenCalledWith(1, {
        name: "table 1",
        capacity: 4,
      }),
    );
  });
});

describe("the list", () => {
  it("opens a table with the keyboard", async () => {
    const user = userEvent.setup();
    api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1"));
    render(<TableManager businessId={1} />);
    const open = await screen.findByRole("button", { name: "Open Table 1" });
    open.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByTestId("detail")).toHaveTextContent("Table 1");
  });

  it("puts the name first and the code last", async () => {
    api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1"));
    render(<TableManager businessId={1} />);
    await screen.findByText("Table 1");
    const headers = screen.getAllByRole("columnheader").map((h) => h.textContent);
    expect(headers[0]).toBe("Name");
    expect(headers.at(-2)).toBe("Code");
  });

  it("keeps a row's actions in view on a narrow screen", async () => {
    api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1"));
    render(<TableManager businessId={1} />);
    await screen.findByText("Table 1");
    const cell = screen.getByRole("link", { name: /guest/i }).closest("td");
    expect(cell).toHaveClass("sticky", "right-0", "bg-white");
    expect(screen.getAllByRole("columnheader").at(-1)).toHaveClass("sticky", "right-0");
  });

  it("shows cards on a phone, each with its QR and guest view", async () => {
    const matchMedia = window.matchMedia;
    window.matchMedia = ((query: string) => ({
      ...matchMedia(query),
      matches: query === "(max-width: 767px)",
      addEventListener: jest.fn(),
      removeEventListener: jest.fn(),
    })) as typeof window.matchMedia;
    try {
      api.getTablesWithStatus.mockResolvedValue(withStatus("Table 1", "Table 2"));
      render(<TableManager businessId={1} />);
      const cards = await screen.findAllByTestId("table-card");
      expect(cards).toHaveLength(2);
      expect(screen.queryByTestId("tables-live-table")).toBeNull();
      const card = within(cards[1]);
      expect(card.getByText(/4 seats/)).toBeInTheDocument();
      expect(card.getByRole("link", { name: "See as guest: Table 2, in a new tab" }))
        .toHaveAttribute("href", "/t/CODE2");
      expect(card.getByRole("button", { name: "Floor actions for Table 2" })).toBeInTheDocument();
      fireEvent.click(card.getByRole("button", { name: "Show QR for Table 2" }));
      expect(await screen.findByTestId("detail")).toHaveTextContent("Table 2");
    } finally {
      window.matchMedia = matchMedia;
    }
  });
});
