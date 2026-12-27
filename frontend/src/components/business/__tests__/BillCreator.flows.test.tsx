/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor, fireEvent } from "@testing-library/react";
import { NextUIProvider } from "@nextui-org/react";
import { visibleTextNotInName } from "@/__tests__/_axeNames";
import { BillCreator } from "../BillCreator";

// --- Mocks for the @/api/* boundaries ---
const mockCreateBill = jest.fn();
const mockCreateOrder = jest.fn();
const mockGetTablesWithStatus = jest.fn();
const mockGetMenu = jest.fn();
const mockGetOffers = jest.fn();
const mockGetBundles = jest.fn();
const mockGetAvailableCounters = jest.fn();
const mockGetSummary = jest.fn();
const mockUseOrderQuote = jest.fn();

const mockPush = jest.fn();
jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: mockPush }),
  usePathname: () => "/business/1/dashboard",
}));

let mockStaffPermissions: string[] | null = null;
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    isStaff: mockStaffPermissions !== null,
    permissions: mockStaffPermissions ?? [],
  }),
}));

const mockToastSuccess = jest.fn();
const mockToastError = jest.fn();

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: {
    success: (...a: unknown[]) => mockToastSuccess(...a),
    error: (...a: unknown[]) => mockToastError(...a),
  },
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  // Echo the key so assertions can target the message key directly.
  getTranslation: (key: string) =>
    key.endsWith("Named") ? `${key} {name}` : key,
}));

jest.mock("@/api/bills", () => ({
  createBill: (...a: unknown[]) => mockCreateBill(...a),
  getActiveBillConflictID: (error: {
    response?: { status?: number; data?: { active_bill_id?: unknown } };
  }) =>
    error.response?.status === 409 &&
    typeof error.response?.data?.active_bill_id === "number"
      ? error.response.data.active_bill_id
      : null,
  isActiveBillStatus: (status: string | undefined) =>
    status === "open" || status === "partial",
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getOffers: (...a: unknown[]) => mockGetOffers(...a),
    getBundles: (...a: unknown[]) => mockGetBundles(...a),
  },
  getTablesWithStatus: (...a: unknown[]) => mockGetTablesWithStatus(...a),
  getMenu: (...a: unknown[]) => mockGetMenu(...a),
}));

jest.mock("@/api/orders", () => ({
  createOrder: (...a: unknown[]) => mockCreateOrder(...a),
}));

jest.mock("@/hooks/useOrderQuote", () => ({
  useOrderQuote: (...a: unknown[]) => mockUseOrderQuote(...a),
}));

jest.mock("@/api/currency", () => ({
  formatCurrency: (amount: number) => `$${(amount || 0).toFixed(2)}`,
}));

jest.mock("@/api/counters", () => ({
  getAvailableCounters: (...a: unknown[]) => mockGetAvailableCounters(...a),
}));

jest.mock("@/api/inventory", () => ({
  inventoryApi: {
    getSummary: (...a: unknown[]) => mockGetSummary(...a),
  },
}));

jest.mock("../ItemCustomizer", () => ({
  ItemCustomizer: ({
    item,
    onAddToCart,
  }: {
    item: { options: unknown[] };
    onAddToCart: (...args: unknown[]) => void;
  }) => (
    <button
      type="button"
      onClick={() => onAddToCart(item, 2, item.options, "")}
    >
      customize now
    </button>
  ),
}));

/** Closes as the bills screen does, so navigation can follow the closing. */
function Closable({
  onClose,
  ...props
}: Omit<React.ComponentProps<typeof BillCreator>, "isOpen">) {
  const [isOpen, setIsOpen] = React.useState(true);
  return (
    <BillCreator
      {...props}
      isOpen={isOpen}
      onClose={() => {
        setIsOpen(false);
        onClose();
      }}
    />
  );
}

const occupiedTable = { id: 7, name: "T7", is_active: true, seats: 4 };
const freeTable = { id: 8, name: "T8", is_active: true, seats: 2 };

const simpleMenu = {
  categories: [
    {
      name: "Mains",
      items: [
        {
          id: "item-1",
          name: "Burger",
          price: 10,
          is_available: true,
          options: [],
        },
      ],
    },
  ],
};

// Build a status-board response (getTablesWithStatus) from the fixed table set
// and the list of active bills; a table is "occupied" when a bill targets it.
function statusBoard(
  tables: Array<{ id: number; name: string; is_active: boolean }>,
  activeBills: Array<{ table_id?: number; [k: string]: unknown }>,
) {
  const occupied = new Set(
    activeBills.map((b) => b.table_id).filter((id): id is number => !!id),
  );
  return {
    tables: tables.map((t) => ({
      table: t,
      status: occupied.has(t.id) ? "occupied" : "available",
      active_bills: occupied.has(t.id) ? [{ id: 1 }] : [],
      active_bills_count: occupied.has(t.id) ? 1 : 0,
      active_bill_physical_item_quantity: 0,
      reservations: [],
      reservations_count: 0,
    })),
  };
}

function primeHappyLoad(
  activeBills: Array<{ table_id?: number; [k: string]: unknown }> = [],
) {
  mockGetTablesWithStatus.mockResolvedValue(
    statusBoard([occupiedTable, freeTable], activeBills),
  );
  mockGetMenu.mockResolvedValue(simpleMenu);
  mockGetOffers.mockResolvedValue([]);
  mockGetBundles.mockResolvedValue([]);
  mockGetAvailableCounters.mockResolvedValue({ counters: [] });
  mockGetSummary.mockResolvedValue(null);
}

beforeEach(() => {
  jest.clearAllMocks();
  mockUseOrderQuote.mockReturnValue({
    quote: {
      subtotal: 10,
      discount: 0,
      net_subtotal: 10,
      tax: 0,
      service_fee: 0,
      tip: 0,
      total: 10,
      lines: [{ key: "item-1", unit_price: 10, quantity: 1, subtotal: 10 }],
    },
    isPending: false,
    error: null,
    isValid: true,
    blockedLines: [],
    refresh: jest.fn(),
  });
});

describe("BillCreator accessible empty-location state", () => {
  it("offers to add tables when there are none, without a counter block", async () => {
    mockGetTablesWithStatus.mockResolvedValue({ tables: [] });
    mockGetMenu.mockResolvedValue(simpleMenu);
    mockGetBundles.mockResolvedValue([]);
    mockGetAvailableCounters.mockResolvedValue({ counters: [] });
    const onClose = jest.fn();

    render(
      <Closable onClose={onClose} businessId={1} onBillCreated={jest.fn()} />,
    );

    await screen.findByText("billCreator.form.noTablesYet");
    expect(screen.queryByText(/selectCounter/)).toBeNull();

    // With dishes already picked, leaving asks first.
    fireEvent.click(screen.getByText("Burger"));
    fireEvent.click(screen.getByText("billCreator.form.addTables"));
    expect(mockPush).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByText("billCreator.discard"));
    await waitFor(() =>
      expect(mockPush).toHaveBeenCalledWith("/business/1/dashboard?tab=tables"),
    );
    expect(onClose).toHaveBeenCalled();
  });

  it("asks for the table before the menu, and marks it only after an attempt", async () => {
    primeHappyLoad([]);
    mockGetAvailableCounters.mockResolvedValue({ counters: [] });
    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
      />,
    );
    const location = await screen.findByTestId("bill-creator-location");
    const dish = screen.getByText("Burger");
    expect(
      location.compareDocumentPosition(dish) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    expect(screen.queryByText("billCreator.validation.selectTable")).toBeNull();
    fireEvent.click(screen.getByText(/billCreator\.buttons\.createBill/));
    expect(
      await screen.findByText("billCreator.validation.selectTable"),
    ).toBeInTheDocument();
    expect(location).toContainElement(document.activeElement as HTMLElement);
    expect(mockCreateBill).not.toHaveBeenCalled();
  });

  it("offers to add menu items when the menu is empty", async () => {
    primeHappyLoad([]);
    mockGetMenu.mockResolvedValue({ categories: [] });
    render(
      <Closable onClose={jest.fn()} businessId={1} onBillCreated={jest.fn()} />,
    );
    fireEvent.click(await screen.findByText("billCreator.menu.addItemsAction"));
    await waitFor(() =>
      expect(mockPush).toHaveBeenCalledWith("/business/1/dashboard?tab=menu"),
    );
  });

  it("does not send a server to pages where they cannot add anything", async () => {
    mockStaffPermissions = ["tables:read", "tables:write", "menu:read"];
    try {
      primeHappyLoad([]);
      mockGetTablesWithStatus.mockResolvedValue({ tables: [] });
      mockGetAvailableCounters.mockResolvedValue({ counters: [] });
      mockGetMenu.mockResolvedValue({ categories: [] });
      render(
        <BillCreator
          isOpen
          onClose={jest.fn()}
          businessId={1}
          onBillCreated={jest.fn()}
        />,
      );
      await screen.findByText("billCreator.form.noTablesYet");
      expect(screen.queryByText("billCreator.form.addTables")).toBeNull();
      expect(screen.queryByText("billCreator.menu.addItemsAction")).toBeNull();
    } finally {
      mockStaffPermissions = null;
    }
  });
});

describe("BillCreator location pickers", () => {
  it("name what they show, so speech users can call them by it", async () => {
    primeHappyLoad([]);
    mockGetAvailableCounters.mockResolvedValue({
      counters: [{ id: 3, name: "Bar", is_active: true }],
    });

    // Without animations: jsdom would leave the dialog at opacity 0, and axe
    // skips what cannot be seen.
    render(
      <NextUIProvider disableAnimation>
        <BillCreator
          isOpen
          onClose={jest.fn()}
          businessId={1}
          onBillCreated={jest.fn()}
        />
      </NextUIProvider>,
    );

    expect(
      await screen.findByRole("button", {
        name: "billCreator.form.selectTable billCreator.form.chooseTable",
      }),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("button", {
        name: "billCreator.form.selectCounter billCreator.form.chooseCounter",
      }),
    ).toBeInTheDocument();
    expect(await visibleTextNotInName(screen.getByRole("dialog"))).toEqual([]);
  });
});

describe("BillCreator second round on an open bill", () => {
  const sendName = /billCreator\.buttons\.sendToKitchen/;
  const openOnBusyTable = async (props = {}) => {
    primeHappyLoad([{ table_id: 7 }]);
    const onBillCreated = jest.fn();
    const onClose = jest.fn();
    render(
      <BillCreator
        isOpen
        onClose={onClose}
        businessId={1}
        onBillCreated={onBillCreated}
        onRecordPayment={jest.fn()}
        initialTableId={7}
        {...props}
      />,
    );
    fireEvent.click(await screen.findByText("Burger"));
    return { onBillCreated, onClose };
  };
  const send = async () =>
    fireEvent.click(await screen.findByRole("button", { name: sendName }));

  it("keeps dishes on their table when a link to another table arrives", async () => {
    primeHappyLoad([{ table_id: 7 }]);
    mockCreateOrder.mockResolvedValue({});
    const form = (tableId: number) => (
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={tableId}
      />
    );
    const { rerender } = render(form(7));
    fireEvent.click(await screen.findByText("Burger"));
    rerender(form(8));
    await send();
    await screen.findByTestId("bill-creator-success");
    // Table 8 is free: moved there, this would have been a new bill.
    expect(mockCreateBill).not.toHaveBeenCalled();
    expect(mockCreateOrder.mock.calls[0][1]).toMatchObject({ bill_id: 1 });
  });

  it("adds the order to the table's bill and creates no second bill", async () => {
    mockCreateOrder.mockResolvedValue({});
    const { onBillCreated } = await openOnBusyTable();
    expect(screen.getByText("billCreator.addTo.title")).toBeInTheDocument();
    expect(mockToastError).not.toHaveBeenCalled();
    await send();
    await screen.findByTestId("bill-creator-success");
    expect(mockCreateBill).not.toHaveBeenCalled();
    expect(mockCreateOrder).toHaveBeenCalledTimes(1);
    expect(mockCreateOrder.mock.calls[0][1]).toMatchObject({
      bill_id: 1,
      // Not on the bill yet: approving the order charges it, once.
      items_on_bill: false,
      items: [{ menu_item_id: "item-1", quantity: 1 }],
    });
    expect(onBillCreated).toHaveBeenCalled();
    expect(screen.getByText("billCreator.success.addedHint")).toBeInTheDocument();
    expect(screen.queryByText("billCreator.success.recordPayment")).toBeNull();
  });

  it("sends one order for two quick presses", async () => {
    let answer: (value: unknown) => void = () => {};
    mockCreateOrder.mockReturnValue(new Promise((r) => (answer = r)));
    await openOnBusyTable();
    const button = await screen.findByRole("button", { name: sendName });
    act(() => {
      button.click();
      button.click();
    });
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalled());
    // Closing now would hide whether it was sent.
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.queryByText("billCreator.discard")).toBeNull();
    await act(async () => answer({}));
    await screen.findByTestId("bill-creator-success");
    expect(mockCreateOrder).toHaveBeenCalledTimes(1);
  });

  it("repeats an unanswered order with the same key and content", async () => {
    mockCreateOrder
      .mockRejectedValueOnce(new Error("Network Error"))
      .mockRejectedValueOnce({ response: { status: 503 } })
      .mockResolvedValueOnce({});
    await openOnBusyTable();
    await send();
    await screen.findByText("billCreator.unclearOrder.title");
    fireEvent.click(screen.getByText("billCreator.unsentOrder.resend"));
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(mockToastError).toHaveBeenCalledTimes(2));
    fireEvent.click(screen.getByText("billCreator.unsentOrder.resend"));
    await screen.findByTestId("bill-creator-success");
    const [first, second, third] = mockCreateOrder.mock.calls;
    expect(first[2].idempotencyKey).toEqual(expect.any(String));
    expect(second).toEqual(first);
    expect(third).toEqual(first);
    expect(mockCreateBill).not.toHaveBeenCalled();
  });

  it("keeps the dishes and starts a new bill when the bill was paid meanwhile", async () => {
    await openOnBusyTable();
    mockCreateOrder.mockRejectedValueOnce({
      response: { status: 409, data: { code: "CONFLICT" } },
    });
    mockGetTablesWithStatus.mockResolvedValue(
      statusBoard([occupiedTable, freeTable], []),
    );
    await send();
    const create = await screen.findByRole("button", {
      name: /billCreator\.buttons\.createBill/,
    });
    expect(mockToastError).toHaveBeenCalledWith(
      "billCreator.messages.billNotOpen",
    );
    mockCreateBill.mockResolvedValue({ bill: { id: 50 } });
    mockCreateOrder.mockResolvedValue({});
    await waitFor(() => expect(create).toBeEnabled());
    fireEvent.click(create);
    await screen.findByTestId("bill-creator-success");
    expect(mockCreateBill.mock.calls[0][1]).toMatchObject({ table_id: 7 });
    const [refused, sent] = mockCreateOrder.mock.calls;
    expect(sent[1]).toMatchObject({ bill_id: 50, items_on_bill: true });
    expect(sent[2].idempotencyKey).not.toBe(refused[2].idempotencyKey);
  });

  it("stays in the form when a dish is refused", async () => {
    await openOnBusyTable();
    mockCreateOrder.mockRejectedValueOnce({
      response: { status: 409, data: { code: "item_not_orderable" } },
    });
    await send();
    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith(
        "billCreator.messages.orderRefused",
      ),
    );
    expect(screen.getByRole("button", { name: sendName })).toBeInTheDocument();
    expect(screen.queryByTestId("bill-creator-unsent-order")).toBeNull();
  });

  it("adds to the bill the bill screen asked for, also at a counter", async () => {
    mockCreateOrder.mockResolvedValue({});
    const target = { id: 73, label: "Counter Bar" };
    await openOnBusyTable({ initialTableId: undefined, addToBill: target });
    expect(screen.getByText("Counter Bar")).toBeInTheDocument();
    await send();
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalled());
    expect(mockCreateOrder.mock.calls[0][1]).toMatchObject({ bill_id: 73 });
    expect(mockCreateBill).not.toHaveBeenCalled();
  });

  it("shows the preset table in one line until Change is pressed", async () => {
    await openOnBusyTable();
    const place = screen.getByTestId("bill-creator-location");
    expect(place).toHaveTextContent("T7");
    expect(screen.queryByRole("button", { name: /selectTable/ })).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: "billCreator.form.changePlaceAria" }),
    );
    expect(
      await screen.findByRole("button", { name: /selectTable/ }),
    ).toHaveTextContent("T7");
  });
});

describe("BillCreator dish notes and Back", () => {
  const open = async () => {
    primeHappyLoad([]);
    const onClose = jest.fn();
    render(
      <BillCreator
        isOpen
        onClose={onClose}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={8}
      />,
    );
    fireEvent.click(await screen.findByText("Burger"));
    return onClose;
  };

  it("sends a note typed on a dish without add-ons", async () => {
    mockCreateBill.mockResolvedValue({ bill: { id: 99 } });
    mockCreateOrder.mockResolvedValue({});
    await open();
    fireEvent.click(
      screen.getByRole("button", { name: "billCreator.billSummary.addNoteAria" }),
    );
    const note = screen.getByRole("textbox", {
      name: "billCreator.billSummary.noteAria",
    });
    fireEvent.change(note, { target: { value: "no onions " } });
    fireEvent.blur(note);
    expect(screen.getByText(/no onions/)).toBeInTheDocument();
    fireEvent.click(
      screen.getByRole("button", { name: /billCreator\.buttons\.createBill/ }),
    );
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalled());
    expect(mockCreateOrder.mock.calls[0][1].items[0]).toMatchObject({
      special_requests: "no onions",
    });
  });

  it("asks before Back drops the order", async () => {
    const onClose = await open();
    act(() => window.history.back());
    fireEvent.click(await screen.findByText("billCreator.keepEditing"));
    expect(onClose).not.toHaveBeenCalled();
    expect(
      screen.getByRole("button", { name: "billCreator.billSummary.addNoteAria" }),
    ).toBeInTheDocument();
  });
});

describe("BillCreator partial failure: bill created but order fails (F3)", () => {
  it("refreshes the list and shows a targeted order-failed message", async () => {
    primeHappyLoad([]);
    mockCreateBill.mockResolvedValue({ bill: { id: 99 } });
    mockCreateOrder.mockRejectedValue(new Error("kitchen down"));

    const onBillCreated = jest.fn();

    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={onBillCreated}
        initialTableId={8}
      />,
    );

    // Wait for the menu item to render, then add it.
    const burger = await screen.findByText("Burger");
    fireEvent.click(burger);

    // Create button label includes the createBill key.
    const createBtn = await screen.findByText(
      /billCreator\.buttons\.createBill/,
    );
    fireEvent.click(createBtn);

    await waitFor(() => expect(mockCreateBill).toHaveBeenCalled());
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalled());

    // Bill row already persisted -> list must refresh.
    await waitFor(() => expect(onBillCreated).toHaveBeenCalled());
    // Targeted message, not the generic create-failed.
    expect(mockToastError).toHaveBeenCalledWith(
      "billCreator.messages.orderCreateFailed",
    );
    expect(mockToastError).not.toHaveBeenCalledWith(
      "billCreator.messages.billCreateFailed",
    );
  });
});

describe("BillCreator when the place got a bill meanwhile", () => {
  const create = async () =>
    fireEvent.click(
      await screen.findByRole("button", {
        name: /billCreator\.buttons\.createBill/,
      }),
    );
  const open = async (props = {}) => {
    primeHappyLoad([]);
    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={8}
        {...props}
      />,
    );
    fireEvent.click(await screen.findByText("Burger"));
  };

  it.each([
    ["counter", { active_bill_id: 73 }, 73],
    ["table", {}, 1],
  ])("keeps the order and adds it to the %s's bill", async (_at, data, id) => {
    mockCreateOrder.mockResolvedValue({});
    await open();
    mockCreateBill.mockRejectedValue({ response: { status: 409, data } });
    mockGetTablesWithStatus.mockResolvedValue(
      statusBoard([freeTable], [{ table_id: 8 }]),
    );
    await create();
    const send = await screen.findByRole("button", {
      name: /billCreator\.buttons\.sendToKitchen/,
    });
    expect(mockToastError).toHaveBeenCalledWith(
      "billCreator.messages.locationOccupied",
    );
    // Nothing is added to another bill without a second press.
    expect(mockCreateOrder).not.toHaveBeenCalled();
    await waitFor(() => expect(send).toBeEnabled());
    fireEvent.click(send);
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalled());
    expect(mockCreateOrder.mock.calls[0][1]).toMatchObject({
      bill_id: id,
      items_on_bill: false,
    });
    expect(mockCreateBill).toHaveBeenCalledTimes(1);
  });

  it("shows the bill instead when it may be this very order", async () => {
    const onViewBill = jest.fn();
    await open({ onViewBill });
    mockCreateBill
      .mockRejectedValueOnce(new Error("Network Error"))
      .mockRejectedValueOnce({
        response: { status: 409, data: { active_bill_id: 73 } },
      });
    await create();
    await waitFor(() => expect(mockToastError).toHaveBeenCalledTimes(1));
    await create();
    await waitFor(() => expect(onViewBill).toHaveBeenCalledWith(73));
    expect(mockCreateOrder).not.toHaveBeenCalled();
    expect(mockToastError).toHaveBeenLastCalledWith(
      "billCreator.messages.billMaybeSaved",
    );
  });
});

describe("BillCreator authoritative item orderability", () => {
  it("keeps an inventory-blocked item visible with its reason but cannot add it", async () => {
    primeHappyLoad([]);
    mockGetMenu.mockResolvedValue({
      ...simpleMenu,
      item_orderability: {
        "item-1": { state: "inventory_out", orderable: false },
      },
    });

    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
      />,
    );

    const burger = await screen.findByText("Burger");
    expect(
      screen.getByText("billCreator.inventoryWarnings.outDescription"),
    ).toBeInTheDocument();
    fireEvent.click(burger);
    expect(
      screen.getByText("billCreator.billSummary.noItemsSelected"),
    ).toBeInTheDocument();
  });

  it("shows inventory warnings while allowing the item to be added", async () => {
    primeHappyLoad([]);
    mockGetMenu.mockResolvedValue({
      ...simpleMenu,
      item_orderability: {
        "item-1": { state: "inventory_warning", orderable: true },
      },
    });

    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
      />,
    );

    const burger = await screen.findByText("Burger");
    expect(
      screen.getByText("billCreator.inventoryWarnings.lowDescription"),
    ).toBeInTheDocument();
    fireEvent.click(burger);
    await waitFor(() => {
      expect(
        screen.queryByText("billCreator.billSummary.noItemsSelected"),
      ).not.toBeInTheDocument();
    });
  });
});

describe("BillCreator authoritative quote gate", () => {
  it("renders tax, service fee, and the authoritative final total", async () => {
    primeHappyLoad([]);
    mockUseOrderQuote.mockReturnValue({
      quote: {
        subtotal: 10,
        discount: 2,
        net_subtotal: 8,
        tax: 0.8,
        service_fee: 0.4,
        tip: 0,
        total: 9.2,
        lines: [],
      },
      isPending: false,
      error: null,
      isValid: true,
      blockedLines: [],
      refresh: jest.fn(),
    });

    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={8}
      />,
    );

    fireEvent.click(await screen.findByText("Burger"));
    expect(screen.getByText("billCreator.billSummary.tax")).toBeInTheDocument();
    expect(
      screen.getByText("billCreator.billSummary.serviceFee"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("billCreator.billSummary.finalTotal"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", {
        name: /billCreator\.buttons\.createBill \$9\.20/,
      }),
    ).toBeEnabled();
  });

  it.each([
    ["pending", { quote: null, isPending: true, error: null, isValid: false }],
    [
      "failed",
      {
        quote: null,
        isPending: false,
        error: new Error("quote failed"),
        isValid: false,
      },
    ],
    ["missing", { quote: null, isPending: false, error: null, isValid: false }],
  ])(
    "disables Create Bill when the current quote is %s",
    async (_state, quoteState) => {
      primeHappyLoad([]);
      mockUseOrderQuote.mockReturnValue({ ...quoteState, refresh: jest.fn() });

      render(
        <BillCreator
          isOpen
          onClose={jest.fn()}
          businessId={1}
          onBillCreated={jest.fn()}
          initialTableId={8}
        />,
      );

      fireEvent.click(await screen.findByText("Burger"));
      const createButton = await screen.findByRole("button", {
        name: /billCreator\.buttons\.createBill/,
      });
      expect(createButton).toBeDisabled();
      fireEvent.click(createButton);
      expect(mockCreateBill).not.toHaveBeenCalled();
    },
  );

  it.each([
    ["inventory_out", "billCreator.messages.quoteBlocked"],
    ["insufficient_stock", "billCreator.messages.quoteInsufficientStockNamed Burger"],
  ])("visibly explains and blocks an authoritative orderability rejection (%s)", async (state, message) => {
    primeHappyLoad([]);
    mockUseOrderQuote.mockReturnValue({
      quote: {
        subtotal: 10,
        discount: 0,
        net_subtotal: 10,
        tax: 0,
        service_fee: 0,
        tip: 0,
        total: 10,
        lines: [
          {
            key: "item-1",
            line_type: "menu_item",
            unit_price: 10,
            quantity: 1,
            subtotal: 10,
            orderability: { state, orderable: false },
          },
        ],
      },
      isPending: false,
      error: null,
      isValid: false,
      blockedLines: [
        {
          key: "item-1",
          line_type: "menu_item",
          unit_price: 10,
          quantity: 1,
          subtotal: 10,
          orderability: { state, orderable: false },
        },
      ],
      refresh: jest.fn(),
    });

    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={8}
      />,
    );

    fireEvent.click(await screen.findByText("Burger"));
    expect(
      screen.getByText(message),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", {
        name: /billCreator\.buttons\.createBill/,
      }),
    ).toBeDisabled();
  });
});

describe("BillCreator new bill in one request", () => {
  it("creates the bill and its order together", async () => {
    primeHappyLoad([]);
    mockCreateBill.mockResolvedValue({ bill: { id: 99 }, order: { id: 5 } });
    const onBillCreated = jest.fn();
    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={onBillCreated}
        initialTableId={8}
      />,
    );
    fireEvent.click(await screen.findByText("Burger"));
    fireEvent.click(await screen.findByText(/billCreator\.buttons\.createBill/));
    await screen.findByTestId("bill-creator-success");
    expect(
      screen.getByText("billCreator.success.sentToKitchen"),
    ).toBeInTheDocument();
    expect(mockCreateBill.mock.calls[0][1]).toMatchObject({
      table_id: 8,
      send_to_kitchen: true,
      items: [{ menu_item_id: "item-1", special_requests: "" }],
    });
    expect(mockCreateOrder).not.toHaveBeenCalled();
    expect(onBillCreated).toHaveBeenCalled();
  });
});

// A server from before send_to_kitchen answers without an order.
describe("BillCreator kitchen resend", () => {
  async function createWithFailedOrder(onClose = jest.fn()) {
    primeHappyLoad([]);
    mockCreateBill.mockResolvedValue({ bill: { id: 99 } });
    mockCreateOrder.mockRejectedValueOnce(new Error("kitchen down"));
    render(
      <BillCreator
        isOpen
        onClose={onClose}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={8}
      />,
    );
    fireEvent.click(await screen.findByText("Burger"));
    fireEvent.click(await screen.findByText(/billCreator\.buttons\.createBill/));
    await screen.findByTestId("bill-creator-unsent-order");
  }

  it("sends the same order again without creating a second bill", async () => {
    await createWithFailedOrder();
    // The bill exists, so nothing on screen may create another one.
    expect(screen.queryByText(/billCreator\.buttons\.createBill/)).toBeNull();

    mockCreateOrder.mockResolvedValueOnce({ order: { id: 1 } });
    fireEvent.click(screen.getByText("billCreator.unsentOrder.resend"));
    await screen.findByTestId("bill-creator-success");

    expect(mockCreateBill).toHaveBeenCalledTimes(1);
    expect(mockCreateOrder).toHaveBeenCalledTimes(2);
    const [first, second] = mockCreateOrder.mock.calls;
    expect(second).toEqual(first);
    expect(first[1]).toMatchObject({ bill_id: 99, items_on_bill: true });
    expect(first[2].idempotencyKey).toBeTruthy();
  });

  it("ends the resend when the items already reached a kitchen order", async () => {
    await createWithFailedOrder();
    mockCreateOrder.mockRejectedValueOnce({
      isAxiosError: true,
      response: { status: 409, data: { code: "order_items_not_on_bill" } },
    });
    fireEvent.click(screen.getByText("billCreator.unsentOrder.resend"));
    await screen.findByTestId("bill-creator-success");
    expect(mockToastError).toHaveBeenLastCalledWith(
      "billCreator.messages.orderAlreadyHandled",
    );
    // Nothing was sent this time, so the step must not claim it.
    expect(screen.queryByText("billCreator.success.sentToKitchen")).toBeNull();
  });

  it("warns that the kitchen got nothing before leaving", async () => {
    const onClose = jest.fn();
    await createWithFailedOrder(onClose);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    fireEvent.click(await screen.findByText("billCreator.unsentOrder.leave"));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });
});

it("sends add-ons as the backend stores them, on top of the dish price", async () => {
  primeHappyLoad([]);
  mockGetMenu.mockResolvedValue({
    categories: [
      {
        name: "Mains",
        items: [
          {
            id: "item-1",
            name: "Burger",
            price: 10,
            is_available: true,
            options: [
              { id: "cheese", name: "Cheese", price_change: 2, is_required: false },
            ],
          },
        ],
      },
    ],
  });
  mockCreateBill.mockResolvedValue({ bill: { id: 99 } });
  mockCreateOrder.mockResolvedValue({ order: { id: 1 } });
  render(
    <BillCreator
      isOpen
      onClose={jest.fn()}
      businessId={1}
      onBillCreated={jest.fn()}
      initialTableId={8}
    />,
  );
  fireEvent.click(await screen.findByText("Burger"));
  fireEvent.click(await screen.findByText("customize now"));
  fireEvent.click(await screen.findByText(/billCreator\.buttons\.createBill/));
  await waitFor(() => expect(mockCreateOrder).toHaveBeenCalled());
  const line = {
    price: 10,
    quantity: 2,
    options: [
      { id: "cheese", name: "Cheese", price_change: 2, is_required: false },
    ],
  };
  expect(mockCreateBill.mock.calls[0][1].items[0]).toMatchObject({
    ...line,
    subtotal: 24,
  });
  expect(mockCreateOrder.mock.calls[0][1].items[0]).toMatchObject(line);
});

it("keeps the cart and creates no order when the bill is refused offline", async () => {
  primeHappyLoad([]);
  mockCreateBill.mockRejectedValue(
    Object.assign(new Error("offline"), { code: "ERR_NETWORK", offline: true }),
  );
  const onClose = jest.fn();
  const onBillCreated = jest.fn();
  render(
    <BillCreator
      isOpen
      onClose={onClose}
      businessId={1}
      onBillCreated={onBillCreated}
      initialTableId={8}
    />,
  );
  fireEvent.click(await screen.findByText("Burger"));
  fireEvent.click(await screen.findByText(/billCreator\.buttons\.createBill/));
  await waitFor(() => expect(mockToastError).toHaveBeenCalled());

  expect(mockCreateOrder).not.toHaveBeenCalled();
  expect(onBillCreated).not.toHaveBeenCalled();
  expect(onClose).not.toHaveBeenCalled();
  expect(mockToastSuccess).not.toHaveBeenCalled();
  expect(
    await screen.findByText(/billCreator\.buttons\.createBill/),
  ).toBeEnabled();
});

describe("BillCreator retry after a lost response", () => {
  const start = async (props = {}) => {
    primeHappyLoad([]);
    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
        initialTableId={8}
        {...props}
      />,
    );
    fireEvent.click(await screen.findByText("Burger"));
  };
  const press = async (times: number) => {
    fireEvent.click(
      await screen.findByRole("button", {
        name: /billCreator\.buttons\.createBill/,
      }),
    );
    await waitFor(() => expect(mockCreateBill).toHaveBeenCalledTimes(times));
    await waitFor(() => expect(mockToastError).toHaveBeenCalledTimes(times));
  };
  const keyOf = (call: number) =>
    mockCreateBill.mock.calls[call][2].idempotencyKey;

  it("repeats the same bill with the same key", async () => {
    mockCreateBill
      .mockRejectedValueOnce(new Error("Network Error"))
      .mockRejectedValueOnce({ response: { status: 503 } });
    await start();
    await press(1);
    await press(2);
    expect(keyOf(0)).toEqual(expect.any(String));
    expect(keyOf(1)).toBe(keyOf(0));
  });

  it("sends the kitchen order once the retry returns the first bill", async () => {
    mockCreateBill
      .mockRejectedValueOnce(new Error("Network Error"))
      .mockResolvedValueOnce({ bill: { id: 55 } });
    mockCreateOrder.mockResolvedValue({});
    await start();
    await press(1);
    expect(mockCreateOrder).not.toHaveBeenCalled();
    fireEvent.click(
      screen.getByRole("button", { name: /billCreator\.buttons\.createBill/ }),
    );
    await waitFor(() => expect(mockCreateOrder).toHaveBeenCalledTimes(1));
    expect(mockCreateOrder.mock.calls[0][1]).toMatchObject({ bill_id: 55 });
    expect(keyOf(1)).toBe(keyOf(0));
  });

  it("uses a new key for a changed bill and after a refusal", async () => {
    mockCreateBill
      .mockRejectedValueOnce(new Error("Network Error"))
      .mockRejectedValueOnce({ response: { status: 400 } })
      .mockRejectedValueOnce(new Error("Network Error"));
    await start();
    await press(1);
    fireEvent.click(screen.getAllByText("Burger")[0]);
    await press(2);
    await press(3);
    expect(new Set([keyOf(0), keyOf(1), keyOf(2)]).size).toBe(3);
  });
});

describe("tables that have a bill, or look taken", () => {
  it("lists them with a hint, and each can be chosen", async () => {
    primeHappyLoad([]);
    mockGetTablesWithStatus.mockResolvedValue({
      tables: [
        {
          table: { id: 1, name: "Free 1", is_active: true },
          status: "available",
          active_bills: [],
        },
        {
          table: { id: 2, name: "Bill 2", is_active: true },
          status: "occupied",
          active_bills: [{ id: 9, table_id: 2 }],
        },
        {
          table: { id: 3, name: "Cooking 3", is_active: true },
          status: "occupied",
          active_bills: [],
        },
      ],
    });
    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
      />,
    );
    fireEvent.click(
      await screen.findByRole("button", { name: /billCreator\.form\.selectTable/ }),
    );
    const taken = await screen.findByRole("option", { name: /Bill 2/ });
    expect(taken).not.toHaveAttribute("aria-disabled", "true");
    expect(taken).toHaveTextContent("billCreator.form.tableHasBill");
    const cooking = screen.getByRole("option", { name: /Cooking 3/ });
    expect(cooking).not.toHaveAttribute("aria-disabled", "true");
    expect(cooking).toHaveTextContent("billCreator.form.tableInKitchen");
  });
});

describe("counters that have a bill", () => {
  const openForm = async () => {
    primeHappyLoad([]);
    mockGetAvailableCounters.mockResolvedValue({
      counters: [{ id: 5, counter_number: 2, name: "Window" }],
      busy_counters: [
        { id: 4, counter_number: 1, name: "Bar", active_bill_id: 73 },
      ],
    });
    render(
      <BillCreator
        isOpen
        onClose={jest.fn()}
        businessId={1}
        onBillCreated={jest.fn()}
      />,
    );
    return screen.findByRole("button", {
      name: /billCreator\.form\.selectCounter/,
    });
  };

  it("lists a busy counter with a hint and adds the order to its bill", async () => {
    mockCreateOrder.mockResolvedValue({});
    fireEvent.click(await openForm());
    const busy = await screen.findByRole("option", { name: /Bar/ });
    expect(busy).toHaveTextContent("billCreator.form.tableHasBill");
    expect(
      screen.getByRole("option", { name: "Window" }),
    ).not.toHaveTextContent("billCreator.form.tableHasBill");
    fireEvent.click(busy);
    fireEvent.click(screen.getByText("Burger"));
    const send = await screen.findByRole("button", {
      name: /billCreator\.buttons\.sendToKitchen/,
    });
    await waitFor(() => expect(send).toBeEnabled());
    fireEvent.click(send);
    await screen.findByTestId("bill-creator-success");
    expect(mockCreateBill).not.toHaveBeenCalled();
    expect(mockCreateOrder.mock.calls[0][1]).toMatchObject({
      bill_id: 73,
      items_on_bill: false,
    });
  });

  it("lets staff change from a table to a counter and back", async () => {
    const counter = await openForm();
    const table = screen.getByRole("button", {
      name: /billCreator\.form\.selectTable/,
    });
    fireEvent.click(counter);
    fireEvent.click(await screen.findByRole("option", { name: "Window" }));
    await waitFor(() => expect(counter).toHaveTextContent("Window"));
    expect(table).toBeEnabled();
    fireEvent.click(table);
    fireEvent.click(await screen.findByRole("option", { name: "T8" }));
    await waitFor(() => expect(table).toHaveTextContent("T8"));
    expect(counter).toBeEnabled();
    expect(counter).not.toHaveTextContent("Window");
  });
});
