/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

const mockReplace = jest.fn();
let mockParams: Record<string, string> = {};
jest.mock("next/navigation", () => ({
  useSearchParams: () => ({ get: (key: string) => mockParams[key] ?? null }),
  useRouter: () => ({ push: jest.fn(), replace: mockReplace }),
  usePathname: () => "/business/1/dashboard",
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, isSuspended: false, loading: false }),
}));
let mockStaff = { isStaff: false, permissions: [] as string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
let mockSSE: {
  enabled: boolean;
  onEvent: (event: { type: string; data: object }) => void;
} | null = null;
jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: (options: typeof mockSSE) => {
    mockSSE = options;
    return {};
  },
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
const mockGetBusinessBills = jest.fn();
const mockGetBill = jest.fn();
const mockCloseBill = jest.fn();
jest.mock("@/api/bills", () => ({
  getBusinessBills: (...args: unknown[]) => mockGetBusinessBills(...args),
  getBill: (...args: unknown[]) => mockGetBill(...args),
  closeBill: (...args: unknown[]) => mockCloseBill(...args),
  isActiveBillStatus: (status: string) => status === "open" || status === "partial",
}));
jest.mock("@/api/business", () => ({
  getBusiness: jest.fn().mockResolvedValue({ default_currency: "USD" }),
}));
jest.mock("../BillFilters", () => ({ BillFilters: () => null }));
jest.mock("../PendingOrdersSection", () => ({
  PendingOrdersSection: () => <div data-testid="pending-orders" />,
}));
jest.mock("../KitchenOrdersToggle", () => ({
  KitchenOrdersToggle: () => <div data-testid="ordering-card" />,
}));
jest.mock("../BillCreator", () => ({
  BillCreator: ({
    isOpen,
    onClose,
    onViewBill,
    addToBill,
    initialTableId,
  }: {
    addToBill?: { id: number; label: string; tableId?: number } | null;
    initialTableId?: number;
    isOpen: boolean;
    onClose: () => void;
    onViewBill?: (id: number) => void;
  }) =>
    isOpen ? (
      <div data-testid="bill-creator">
        {`target:${JSON.stringify(addToBill ?? null)} table:${initialTableId}`}
        <button onClick={onClose}>creator close</button>
        <button
          onClick={() => {
            onClose();
            onViewBill?.(7);
          }}
        >
          creator view bill
        </button>
      </div>
    ) : null,
}));
jest.mock("../BillDisplayMode", () => ({
  __esModule: true,
  default: ({ onCreateBill }: { onCreateBill?: () => void }) => (
    <div data-testid="display">
      {onCreateBill ? (
        <button onClick={onCreateBill}>display create</button>
      ) : null}
    </div>
  ),
}));
jest.mock("../BillsTable", () => ({
  BillsTable: ({
    onViewBill,
    onCloseBill,
    onRecordPayment,
  }: {
    onViewBill: (id: number) => void;
    onCloseBill: (id: number) => void;
    onRecordPayment: (id: number) => void;
  }) => (
    <>
      <button onClick={() => onRecordPayment(7)}>record</button>
      <button onClick={() => onViewBill(7)}>view</button>
      <button onClick={() => onCloseBill(7)}>close</button>
    </>
  ),
}));
jest.mock("../BillDetailsModal", () => ({
  BillDetailsModal: ({
    isOpen,
    bill,
    onBillUpdated,
    onClose,
    onAddDishes,
    autoOpenRecordPayment,
  }: {
    onAddDishes?: (bill: unknown) => void;
    autoOpenRecordPayment?: boolean;
    isOpen: boolean;
    bill: { bill: { total_amount: number } } | null;
    onBillUpdated: () => void;
    onClose: () => void;
  }) =>
    isOpen ? (
      <div data-testid="details">
        total:{bill?.bill.total_amount}
        {autoOpenRecordPayment ? <span>payment form</span> : null}
        <button onClick={onBillUpdated}>edited</button>
        {onAddDishes ? (
          <button onClick={() => onAddDishes(bill?.bill)}>add dishes</button>
        ) : null}
        <button
          onClick={() => {
            onBillUpdated();
            onClose();
          }}
        >
          voided
        </button>
      </div>
    ) : null,
}));

import toast from "react-hot-toast";
import { BillManager } from "@/components/business/BillManager";
import type { Bill } from "@/api/bills";

const bill = (over: object = {}) =>
  ({
    id: 7,
    business_id: 1,
    table_id: 7,
    bill_number: "B-7",
    items: "[]",
    total_amount: 10,
    paid_amount: 0,
    tip_amount: 0,
    status: "open",
    created_at: "2026-12-01T12:00:00Z",
    updated_at: "2026-12-01T12:00:00Z",
    ...over,
  }) as unknown as Bill;

const renderManager = (
  props: Partial<React.ComponentProps<typeof BillManager>> = {},
) =>
  render(
    <BillManager
      businessId={1}
      globalBills={[]}
      globalOrders={{}}
      kitchenEnabled
      kitchenStatusLoading={false}
      onKitchenStatusChange={jest.fn()}
      onOrderStatusChange={jest.fn()}
      {...props}
    />,
  );

beforeEach(() => {
  jest.clearAllMocks();
  mockParams = {};
  mockStaff = { isStaff: false, permissions: [] };
  mockGetBusinessBills.mockResolvedValue({ bills: [bill()], total: 1, total_pages: 1 });
  mockGetBill.mockResolvedValue({ bill: bill(), items: [] });
  mockCloseBill.mockResolvedValue({});
});

it("does not reopen the bill that a void just closed", async () => {
  renderManager();
  fireEvent.click(await screen.findByText("view"));
  fireEvent.click(await screen.findByText("voided"));
  await waitFor(() => expect(mockGetBusinessBills).toHaveBeenCalledTimes(2));
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  expect(screen.queryByTestId("details")).toBeNull();
});

it("still refreshes an open bill after an edit", async () => {
  renderManager();
  fireEvent.click(await screen.findByText("view"));
  await screen.findByText(/total:10/);
  mockGetBill.mockResolvedValue({ bill: bill({ total_amount: 25 }), items: [] });
  fireEvent.click(screen.getByText("edited"));
  expect(await screen.findByText(/total:25/)).toBeInTheDocument();
});

it("shows what a refund elsewhere changed on an open paid bill", async () => {
  mockGetBill.mockResolvedValue({
    bill: bill({ status: "paid", total_amount: 10 }),
    items: [],
  });
  renderManager();
  expect(mockSSE?.enabled).toBe(false);
  fireEvent.click(await screen.findByText("view"));
  await screen.findByText(/total:10/);
  expect(mockSSE?.enabled).toBe(true);

  mockGetBill.mockClear();
  mockGetBill.mockResolvedValue({
    bill: bill({ status: "paid", total_amount: 6 }),
    items: [],
  });
  act(() => mockSSE?.onEvent({ type: "bill.updated", data: { bill_id: 8 } }));
  expect(mockGetBill).not.toHaveBeenCalled();
  act(() => mockSSE?.onEvent({ type: "bill.updated", data: { bill_id: 7 } }));
  expect(await screen.findByText(/total:6/)).toBeInTheDocument();
  expect(mockGetBill).toHaveBeenCalledTimes(1);
});

it("leaves changes of a bill in the live list to that list", async () => {
  renderManager({ globalBills: [bill()] });
  fireEvent.click(await screen.findByText("view"));
  await screen.findByTestId("details");
  mockGetBill.mockClear();
  act(() => mockSSE?.onEvent({ type: "bill.updated", data: { bill_id: 7 } }));
  expect(mockGetBill).not.toHaveBeenCalled();
});

describe("an open bill window while others work on the bill", () => {
  const open = async () => {
    const manager = (globalBills: Bill[]) => (
      <BillManager
        businessId={1}
        globalBills={globalBills}
        globalOrders={{}}
        kitchenEnabled
        kitchenStatusLoading={false}
        onKitchenStatusChange={jest.fn()}
        onOrderStatusChange={jest.fn()}
      />
    );
    const { rerender } = render(manager([bill()]));
    fireEvent.click(await screen.findByText("view"));
    await screen.findByText(/total:10/);
    mockGetBill.mockClear();
    return (globalBills: Bill[]) => rerender(manager(globalBills));
  };

  it.each(["bill.closed", "bill.abandoned"])(
    "reloads once on %s, though its row leaves the live list as well",
    async (type) => {
      const setLive = await open();
      mockGetBill.mockResolvedValue({
        bill: bill({ status: "closed", total_amount: 11 }),
        items: [],
      });
      act(() => mockSSE?.onEvent({ type, data: { bill_id: 8 } }));
      expect(mockGetBill).not.toHaveBeenCalled();
      act(() => mockSSE?.onEvent({ type, data: { bill_id: 7 } }));
      setLive([]);
      expect(await screen.findByText(/total:11/)).toBeInTheDocument();
      expect(mockGetBill).toHaveBeenCalledTimes(1);
    },
  );

  it("reloads when the bill left the live list and the event was missed", async () => {
    const setLive = await open();
    mockGetBill.mockResolvedValue({
      bill: bill({ status: "paid", total_amount: 12 }),
      items: [],
    });
    setLive([bill({ id: 9 })]);
    expect(await screen.findByText(/total:12/)).toBeInTheDocument();
    setLive([bill({ id: 9, total_amount: 3 })]);
    expect(mockGetBill).toHaveBeenCalledTimes(1);
  });

  it("asks again when a second change arrives during a reload", async () => {
    const setLive = await open();
    let answerFirst: (value: unknown) => void = () => undefined;
    mockGetBill.mockReturnValueOnce(
      new Promise((resolve) => {
        answerFirst = resolve;
      }),
    );
    mockGetBill.mockResolvedValue({
      bill: bill({ paid_amount: 8, total_amount: 14 }),
      items: [],
    });
    setLive([bill({ paid_amount: 5 })]);
    expect(mockGetBill).toHaveBeenCalledTimes(1);
    // Another bill's news is no reason to ask again, a second payment is.
    setLive([bill({ paid_amount: 5 }), bill({ id: 9 })]);
    setLive([bill({ paid_amount: 8 }), bill({ id: 9 })]);
    expect(mockGetBill).toHaveBeenCalledTimes(1);
    await act(async () =>
      answerFirst({ bill: bill({ paid_amount: 5, total_amount: 13 }), items: [] }),
    );
    expect(await screen.findByText(/total:14/)).toBeInTheDocument();
    expect(mockGetBill).toHaveBeenCalledTimes(2);
  });

  it("asks once when nothing changed during the reload", async () => {
    const setLive = await open();
    mockGetBill.mockResolvedValue({
      bill: bill({ paid_amount: 5, total_amount: 13 }),
      items: [],
    });
    setLive([bill({ paid_amount: 5 })]);
    setLive([bill({ paid_amount: 5 }), bill({ id: 9 })]);
    expect(await screen.findByText(/total:13/)).toBeInTheDocument();
    expect(mockGetBill).toHaveBeenCalledTimes(1);
  });
});

it("opens the payment form only for the press that asked for it", async () => {
  renderManager();
  mockGetBill.mockRejectedValueOnce(new Error("offline"));
  const consoleError = jest.spyOn(console, "error").mockImplementation();
  fireEvent.click(await screen.findByText("record"));
  await waitFor(() => expect(toast.error).toHaveBeenCalled());
  consoleError.mockRestore();
  fireEvent.click(screen.getByText("view"));
  await screen.findByTestId("details");
  expect(screen.queryByText("payment form")).toBeNull();
  fireEvent.click(screen.getByText("record"));
  expect(await screen.findByText("payment form")).toBeInTheDocument();
});

it("creates a bill from the full-screen display", async () => {
  renderManager();
  fireEvent.click(await screen.findByText("billManager.buttons.launchDisplay"));
  fireEvent.click(await screen.findByText("display create"));
  expect(await screen.findByTestId("bill-creator")).toBeInTheDocument();
});

it("asks before closing a bill and says it closed", async () => {
  renderManager();
  fireEvent.click(await screen.findByText("close"));
  const confirm = await screen.findByText(
    "billManager.confirmation.closeBillConfirm",
  );
  expect(mockCloseBill).not.toHaveBeenCalled();
  fireEvent.click(confirm);
  await waitFor(() => expect(mockCloseBill).toHaveBeenCalledWith(7));
  await waitFor(() =>
    expect(toast.success).toHaveBeenCalledWith("billManager.messages.billClosed"),
  );
});

it("hides create, also from a table link, without bills:create", async () => {
  mockStaff = { isStaff: true, permissions: ["bills:read"] };
  mockParams = { tableId: "3" };
  renderManager();
  await screen.findByText("view");
  expect(screen.queryByText("billManager.buttons.createBill")).toBeNull();
  expect(screen.queryByTestId("bill-creator")).toBeNull();
});

describe("with ordering turned off", () => {
  it("still lists open bills and opens them for payment", async () => {
    renderManager({ kitchenEnabled: false });
    fireEvent.click(await screen.findByText("view"));
    expect(await screen.findByTestId("details")).toBeInTheDocument();
    expect(screen.getByTestId("ordering-card")).toBeInTheDocument();
  });

  it("starts no new bill, not from a table link or the display either", async () => {
    mockParams = { tableId: "3" };
    renderManager({ kitchenEnabled: false });
    await screen.findByText("view");
    expect(screen.queryByText("billManager.buttons.createBill")).toBeNull();
    expect(screen.queryByTestId("bill-creator")).toBeNull();
    fireEvent.click(screen.getByText("billManager.buttons.launchDisplay"));
    expect(await screen.findByTestId("display")).toBeInTheDocument();
    expect(screen.queryByText("display create")).toBeNull();
  });

  it("shows waiting orders only when some are left", async () => {
    const { unmount } = renderManager({ kitchenEnabled: false });
    await screen.findByText("view");
    expect(screen.queryByTestId("pending-orders")).toBeNull();
    unmount();
    renderManager({
      kitchenEnabled: false,
      globalOrders: { 7: [{ id: 1, status: "pending" }] } as never,
    });
    expect(await screen.findByTestId("pending-orders")).toBeInTheDocument();
  });

  it("offers to turn ordering on only to staff who may", async () => {
    mockStaff = { isStaff: true, permissions: ["bills:read"] };
    const { unmount } = renderManager({ kitchenEnabled: false });
    await screen.findByText("view");
    expect(screen.queryByTestId("ordering-card")).toBeNull();
    unmount();
    mockStaff.permissions = ["bills:read", "settings:write"];
    renderManager({ kitchenEnabled: false });
    expect(await screen.findByTestId("ordering-card")).toBeInTheDocument();
  });
});

describe("table link", () => {
  afterEach(() => window.history.replaceState({}, "", "/"));

  it("leaves the address once the new-bill form closes", async () => {
    mockParams = { tableId: "3" };
    window.history.replaceState({}, "", "/business/1/dashboard?tab=bills&tableId=3");
    renderManager();
    fireEvent.click(await screen.findByText("creator close"));
    expect(mockReplace).toHaveBeenLastCalledWith(
      "/business/1/dashboard?tab=bills",
      { scroll: false },
    );
  });

  it("does not come back with the bill that was just created", async () => {
    mockParams = { tableId: "3" };
    window.history.replaceState({}, "", "/business/1/dashboard?tab=bills&tableId=3");
    renderManager();
    fireEvent.click(await screen.findByText("creator view bill"));
    await screen.findByTestId("details");
    expect(mockReplace).toHaveBeenLastCalledWith(
      "/business/1/dashboard?tab=bills&billId=7",
      { scroll: false },
    );
  });
});

describe("adding dishes to an open bill", () => {
  it("opens the order form on that bill, not on a table link", async () => {
    mockGetBill.mockResolvedValue({
      bill: bill({ status: "partial", table_name: "Mesa 7" }),
      items: [],
    });
    renderManager();
    fireEvent.click(await screen.findByText("view"));
    fireEvent.click(await screen.findByText("add dishes"));
    const form = await screen.findByTestId("bill-creator");
    expect(form).toHaveTextContent(/"id":7/);
    expect(form).toHaveTextContent(/Mesa 7/);
    expect(form).toHaveTextContent(/table:undefined/);
    expect(screen.queryByTestId("details")).toBeNull();
    // The next new bill must not go to that bill.
    fireEvent.click(screen.getByText("creator close"));
    fireEvent.click(await screen.findByText("billManager.buttons.createBill"));
    expect(await screen.findByTestId("bill-creator")).toHaveTextContent(
      /target:null/,
    );
  });

  it("is not offered to staff who may not start orders", async () => {
    mockStaff = { isStaff: true, permissions: ["bills:read"] };
    renderManager();
    fireEvent.click(await screen.findByText("view"));
    await screen.findByTestId("details");
    expect(screen.queryByText("add dishes")).toBeNull();
  });
});
