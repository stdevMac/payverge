/** @jest-environment jsdom */
/** Cancelling an order from the bills screen when money is on the bill. */
import React from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useSearchParams: () => ({ get: () => null }),
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
  usePathname: () => "/business/1/dashboard",
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, isSuspended: false, loading: false }),
}));
let mockStaff: Record<string, unknown> = {};
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
const mockToast = jest.fn();
const mockToastError = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: Object.assign((...a: unknown[]) => mockToast(...a), {
    success: jest.fn(),
    error: (...a: unknown[]) => mockToastError(...a),
  }),
}));
const mockGetBusinessBills = jest.fn();
const mockGetBill = jest.fn();
jest.mock("@/api/bills", () => ({
  getBusinessBills: (...args: unknown[]) => mockGetBusinessBills(...args),
  getBill: (...args: unknown[]) => mockGetBill(...args),
  isActiveBillStatus: (status: string) => status === "open" || status === "partial",
}));
jest.mock("@/api/business", () => ({
  getBusiness: jest.fn().mockResolvedValue({ default_currency: "USD" }),
}));
jest.mock("../BillFilters", () => ({ BillFilters: () => null }));
jest.mock("../PendingOrdersSection", () => ({
  PendingOrdersSection: ({
    onRejectOrder,
    waitingFor,
  }: {
    onRejectOrder: (id: number) => void;
    waitingFor?: string;
  }) =>
    waitingFor === "staff" ? (
      <button onClick={() => onRejectOrder(3)}>reject</button>
    ) : null,
}));
jest.mock("../KitchenOrdersToggle", () => ({ KitchenOrdersToggle: () => null }));
jest.mock("../BillCreator", () => ({ BillCreator: () => null }));
jest.mock("../BillDisplayMode", () => ({ __esModule: true, default: () => null }));
jest.mock("../BillsTable", () => ({ BillsTable: () => <div>bills</div> }));
jest.mock("../BillDetailsModal", () => ({ BillDetailsModal: () => null }));

import { ManagerPinProvider } from "@/components/business/managerPin";
import { BillManager } from "@/components/business/BillManager";

const bill = (paid: number) => ({
  id: 7,
  business_id: 1,
  table_id: 7,
  bill_number: "B-7",
  items: "[]",
  total_amount: 30,
  paid_amount: paid,
  status: paid ? "partial" : "open",
  created_at: "2026-12-01T12:00:00Z",
  updated_at: "2026-12-01T12:00:00Z",
});

function show(paid: number, onOrderStatusChange = jest.fn()) {
  mockGetBusinessBills.mockResolvedValue({
    bills: [bill(paid)],
    total: 1,
    total_pages: 1,
  });
  render(
    <BillManager
      businessId={1}
      globalBills={[bill(paid)] as never}
      globalOrders={
        {
          7: [
            {
              id: 3,
              bill_id: 7,
              order_number: "O-3",
              status: "pending",
              items: "[]",
              currency: "USD",
              created_at: "2026-12-01T12:00:00Z",
              // Older than the payment the bills already show.
              bill: { id: 7, paid_amount: 0 },
            },
          ],
        } as never
      }
      kitchenEnabled
      kitchenStatusLoading={false}
      onKitchenStatusChange={jest.fn()}
      onOrderStatusChange={onOrderStatusChange}
    />,
    { wrapper: ManagerPinProvider },
  );
}

beforeEach(() => {
  jest.clearAllMocks();
  mockStaff = { isStaff: false, permissions: [] };
});

it("warns about the payment, reloads the bills and says what is due", async () => {
  const change = jest.fn().mockResolvedValue({ id: 3, refund_due: 12 });
  show(20, change);
  fireEvent.click(await screen.findByText("reject"));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByTestId("paid-cancel-notice")).toBeInTheDocument();
  const loads = mockGetBusinessBills.mock.calls.length;
  const reason = within(dialog).queryByRole("textbox");
  if (reason) fireEvent.change(reason, { target: { value: "sold out" } });
  fireEvent.click(
    within(dialog).getByRole("button", { name: /cancelOrderConfirm/ }),
  );
  await waitFor(() => expect(change).toHaveBeenCalled());
  await waitFor(() =>
    expect(mockToast).toHaveBeenCalledWith(
      "billManager.cancelRefund.due",
      // One message per bill, so that the newest total replaces the last one.
      expect.objectContaining({ id: "refund-due-7" }),
    ),
  );
  expect(mockGetBusinessBills.mock.calls.length).toBeGreaterThan(loads);
});

it("has no such note on an unpaid bill", async () => {
  show(0);
  fireEvent.click(await screen.findByText("reject"));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).queryByTestId("paid-cancel-notice")).toBeNull();
});

it("tells a waiter before the reason is typed that a manager must do it", async () => {
  mockStaff = { isStaff: true, permissions: ["orders:write", "bills:payment"] };
  mockGetBill.mockResolvedValue({ bill: bill(20), items: [{ order_id: 3 }] });
  show(20);
  fireEvent.click(await screen.findByText("reject"));
  await waitFor(() =>
    expect(mockToastError).toHaveBeenCalledWith(
      "billManager.pendingOrders.askManagerToCancel",
    ),
  );
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("asks a manager for the PIN and cancels with it", async () => {
  const change = jest
    .fn()
    .mockRejectedValueOnce(
      Object.assign(new Error("403"), {
        response: { status: 403, data: { code: "pin_required" } },
      }),
    )
    .mockResolvedValue({ id: 3 });
  show(20, change);
  fireEvent.click(await screen.findByText("reject"));
  const dialog = await screen.findByRole("dialog");
  const reason = within(dialog).queryByRole("textbox");
  if (reason) fireEvent.change(reason, { target: { value: "sold out" } });
  fireEvent.click(
    within(dialog).getByRole("button", { name: /cancelOrderConfirm/ }),
  );
  await screen.findByText("managerPin.title");
  for (const key of ["4", "8", "2", "9", "Enter"]) {
    fireEvent.keyDown(window, { key });
  }
  await waitFor(() => expect(change).toHaveBeenCalledTimes(2));
  expect(change.mock.calls[1][4]).toBe("4829");
  expect(mockToastError).not.toHaveBeenCalled();
});
