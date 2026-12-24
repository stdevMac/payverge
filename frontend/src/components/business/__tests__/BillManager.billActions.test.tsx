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
jest.mock("../PendingOrdersSection", () => ({ PendingOrdersSection: () => null }));
jest.mock("../KitchenOrdersToggle", () => ({ KitchenOrdersToggle: () => null }));
jest.mock("../BillCreator", () => ({
  BillCreator: ({ isOpen }: { isOpen: boolean }) =>
    isOpen ? <div data-testid="bill-creator" /> : null,
}));
jest.mock("../BillDisplayMode", () => ({
  __esModule: true,
  default: ({ onCreateBill }: { onCreateBill: () => void }) => (
    <button onClick={onCreateBill}>display create</button>
  ),
}));
jest.mock("../BillsTable", () => ({
  BillsTable: ({
    onViewBill,
    onCloseBill,
  }: {
    onViewBill: (id: number) => void;
    onCloseBill: (id: number) => void;
  }) => (
    <>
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
  }: {
    isOpen: boolean;
    bill: { bill: { total_amount: number } } | null;
    onBillUpdated: () => void;
    onClose: () => void;
  }) =>
    isOpen ? (
      <div data-testid="details">
        total:{bill?.bill.total_amount}
        <button onClick={onBillUpdated}>edited</button>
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

const renderManager = () =>
  render(
    <BillManager
      businessId={1}
      globalBills={[]}
      globalOrders={{}}
      kitchenEnabled
      kitchenStatusLoading={false}
      onKitchenStatusChange={jest.fn()}
      onOrderStatusChange={jest.fn()}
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
