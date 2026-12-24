/** @jest-environment jsdom */
/**
 * Bill controls follow the permission the backend asks for: staff never see a
 * button that can only answer 403.
 */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

let mockStaff = { isStaff: true, permissions: [] as string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockStaff.isStaff }),
}));
jest.mock("react-hot-toast", () => {
  const toast = { success: jest.fn(), error: jest.fn() };
  return { __esModule: true, default: toast, toast };
});
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
const mockGetBill = jest.fn();
jest.mock("@/api/bills", () => ({
  ...jest.requireActual("@/api/bills"),
  getBill: (...args: unknown[]) => mockGetBill(...args),
  getBillAudit: jest.fn().mockResolvedValue({
    entries: [
      {
        id: 1,
        action: "void",
        target_type: "bill_item",
        reason: "spilled",
        pin_present: true,
        created_at: "2026-12-01T10:00:00Z",
      },
    ],
  }),
}));
jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => ({ degraded: false, blocked: false, reconnect: jest.fn() }),
}));
jest.mock("@/components/business/managerPin/ManagerPinProvider", () => ({
  useWithManagerPin: () => ({
    withManagerPin: (fn: (pin?: string) => Promise<unknown>) => fn(),
  }),
}));
jest.mock("@/components/business/CryptoRefundPanel", () => ({
  CryptoRefundPanel: ({ payment }: { payment: { id: number } }) => (
    <div data-testid={`crypto-panel-${payment.id}`} />
  ),
}));
jest.mock("@/components/business/BillItemEditor", () => ({
  BillItemEditor: () => <div data-testid="item-editor" />,
}));
const mockRecordPayment = jest.fn((_props: { canRecordPayment?: boolean }) => null);
jest.mock("@/components/business/BillRecordPayment", () => ({
  BillRecordPayment: (props: { canRecordPayment?: boolean }) =>
    mockRecordPayment(props),
}));
jest.mock("../operational-alerts/OperationalAlertClaimStatus", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    paymentBreakdown: null,
    pendingPayments: [
      {
        id: "p1",
        amount: "5000000",
        paymentMethod: 1,
        participantName: "Ana",
        participantAddress: "guest",
        timestamp: Math.floor(Date.now() / 1000),
      },
    ],
    loading: false,
    markPayment: jest.fn(),
    rejectPayment: jest.fn(),
  }),
}));

import AlternativePaymentManager from "../AlternativePaymentManager";
import BillDisplayMode from "../BillDisplayMode";
import { BillsTable } from "../BillsTable";
import { BillVoidRefundActions } from "../BillVoidRefundActions";
import { PendingOrdersSection } from "../PendingOrdersSection";
import type { Bill, BillWithItemsResponse } from "@/api/bills";
import type { Order } from "@/api/orders";

const t = (key: string) => key;
const bill = {
  id: 7,
  business_id: 1,
  table_id: 3,
  bill_number: "B-7",
  items: "[]",
  notes: "",
  subtotal: 20,
  tax_amount: 0,
  service_fee_amount: 0,
  total_amount: 20,
  paid_amount: 0,
  tip_amount: 0,
  currency: "USD",
  status: "open",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
} as unknown as Bill;

/** Nothing left to pay, so it can be closed. */
const emptyBill = { ...bill, subtotal: 0, total_amount: 0 } as Bill;

const asStaff = (...permissions: string[]) => {
  mockStaff = { isStaff: true, permissions };
};

beforeEach(() => {
  jest.clearAllMocks();
  mockGetBill.mockResolvedValue({ bill, items: [], history: [] });
});

describe("bills list", () => {
  const renderTable = (bills: Bill[]) =>
    render(
      <BillsTable
        bills={bills}
        isActive
        actionLoading={null}
        onViewBill={jest.fn()}
        onCloseBill={jest.fn()}
        onCreateBill={jest.fn()}
        onResetFilters={jest.fn()}
        tString={t}
        businessId={1}
      />,
    );

  it("offers close only with bills:close", () => {
    asStaff("bills:read");
    const { unmount } = renderTable([emptyBill]);
    expect(screen.queryByTestId("bill-row-overflow")).toBeNull();
    unmount();
    asStaff("bills:read", "bills:close");
    renderTable([emptyBill]);
    expect(screen.getByTestId("bill-row-overflow")).toBeInTheDocument();
  });

  it("offers create on the empty list only with bills:create", () => {
    asStaff("bills:read");
    const { unmount } = renderTable([]);
    expect(screen.queryByText("buttons.createBill")).toBeNull();
    unmount();
    asStaff("bills:create", "orders:create");
    renderTable([]);
    expect(screen.getByText("buttons.createBill")).toBeInTheDocument();
  });
});

describe("pending orders", () => {
  const order = {
    id: 1,
    bill_id: 7,
    order_number: "O-1",
    status: "pending",
    items: "[]",
    currency: "USD",
    created_at: new Date().toISOString(),
  } as unknown as Order;
  const renderPending = () =>
    render(
      <PendingOrdersSection
        orders={{ 7: [order] }}
        actionLoading={null}
        onApproveOrder={jest.fn()}
        onRejectOrder={jest.fn()}
        tString={t}
      />,
    );

  it("offers approve and cancel only with orders:status", () => {
    asStaff("orders:read");
    const { unmount } = renderPending();
    expect(screen.queryByText("approve")).toBeNull();
    expect(screen.queryByText("cancelOrder")).toBeNull();
    unmount();
    asStaff("orders:read", "orders:status");
    renderPending();
    expect(screen.getByText("approve")).toBeInTheDocument();
    expect(screen.getByText("cancelOrder")).toBeInTheDocument();
  });
});

describe("full-screen bill display", () => {
  const onCloseBill = jest.fn();
  const onCreateBill = jest.fn();
  const renderDisplay = async (shown: Bill = emptyBill) => {
    mockGetBill.mockResolvedValue({ bill: shown, items: [], history: [] });
    render(
      <BillDisplayMode
        bills={[shown]}
        orders={{}}
        onExit={jest.fn()}
        onCloseBill={onCloseBill}
        onCreateBill={onCreateBill}
        onBillUpdated={jest.fn()}
        businessId={1}
        tString={t}
      />,
    );
    await screen.findByLabelText("display.closeDetailPanelAria");
  };

  it("hides and disarms what the role cannot do", async () => {
    asStaff("bills:read");
    await renderDisplay();
    expect(screen.queryByText("buttons.createBill")).toBeNull();
    expect(screen.queryByText("buttons.closeBill")).toBeNull();
    expect(screen.queryByText("buttons.editItems")).toBeNull();
    for (const key of ["n", "c", "e"]) fireEvent.keyDown(window, { key });
    expect(onCreateBill).not.toHaveBeenCalled();
    expect(onCloseBill).not.toHaveBeenCalled();
    expect(screen.queryByTestId("item-editor")).toBeNull();
    expect(mockRecordPayment).toHaveBeenLastCalledWith(
      expect.objectContaining({ canRecordPayment: false }),
    );
  });

  it("leaves browser shortcuts alone and answers the plain keys", async () => {
    mockStaff = { isStaff: false, permissions: [] };
    await renderDisplay();
    for (const modifier of ["ctrlKey", "metaKey", "altKey"]) {
      for (const key of ["c", "n"]) {
        fireEvent.keyDown(window, { key, [modifier]: true });
      }
    }
    expect(onCloseBill).not.toHaveBeenCalled();
    expect(onCreateBill).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: "c" });
    fireEvent.keyDown(window, { key: "n" });
    expect(onCloseBill).toHaveBeenCalledWith(7);
    expect(onCreateBill).toHaveBeenCalledTimes(1);
  });

  it("does not act behind an open dialog", async () => {
    mockStaff = { isStaff: false, permissions: [] };
    await renderDisplay();
    const dialog = document.createElement("section");
    dialog.setAttribute("role", "dialog");
    document.body.append(dialog);
    fireEvent.keyDown(window, { key: "c" });
    dialog.remove();
    expect(onCloseBill).not.toHaveBeenCalled();
  });

  it("keeps working while the cookie banner is up", async () => {
    mockStaff = { isStaff: false, permissions: [] };
    await renderDisplay();
    const banner = document.createElement("div");
    banner.setAttribute("role", "dialog");
    banner.setAttribute("aria-modal", "true");
    banner.setAttribute("data-cookie-consent", "");
    document.body.append(banner);
    fireEvent.keyDown(window, { key: "c" });
    expect(onCloseBill).toHaveBeenCalledWith(7);
    // The banner answers Escape itself; the bill behind it stays open.
    const answer = (event: Event) => event.preventDefault();
    document.addEventListener("keydown", answer);
    fireEvent.keyDown(document.body, { key: "Escape" });
    document.removeEventListener("keydown", answer);
    banner.remove();
    expect(
      screen.getByLabelText("display.closeDetailPanelAria"),
    ).toBeInTheDocument();
  });

  it("does not offer to close a bill with money left to pay", async () => {
    mockStaff = { isStaff: false, permissions: [] };
    await renderDisplay(bill);
    expect(screen.queryByText("buttons.closeBill")).toBeNull();
    fireEvent.keyDown(window, { key: "c" });
    expect(onCloseBill).not.toHaveBeenCalled();
    expect(mockRecordPayment).toHaveBeenLastCalledWith(
      expect.objectContaining({ canRecordPayment: true }),
    );
  });
});

describe("void and refund", () => {
  const payment = (id: number, extra: object) => ({
    id,
    bill_id: 7,
    amount: 10,
    tip_amount: 0,
    status: "confirmed",
    ...extra,
  });
  const renderActions = async (extra: object) => {
    render(
      <BillVoidRefundActions
        bill={
          { bill: { ...bill, ...extra }, items: [] } as unknown as BillWithItemsResponse
        }
        onRefresh={jest.fn()}
        onCloseParent={jest.fn()}
        currency="USD"
      />,
    );
    await screen.findByText("spilled");
  };
  const paid = {
    status: "paid",
    paid_amount: 40,
    payments: [
      payment(1, { payment_method: "crypto", tx_hash: "0xabc" }),
      payment(2, { payment_method: "cross_chain", tx_hash: "0xdef" }),
      payment(3, { payment_method: "crypto", tx_hash: "plugin_stripe_9" }),
    ],
    alternative_payments: [payment(4, { payment_method: "cash" })],
  };

  it("keeps the audit log but hides the actions without bills:refund", async () => {
    asStaff("bills:read", "bills:close");
    await renderActions({});
    expect(screen.queryByText("billManager.voidRefund.actions.voidBill")).toBeNull();
  });

  it("offers them to delegated staff", async () => {
    asStaff("bills:refund");
    await renderActions({});
    expect(
      screen.getByText("billManager.voidRefund.actions.voidBill"),
    ).toBeInTheDocument();
  });

  it("hides refund and crypto refund without their permissions", async () => {
    asStaff("bills:read");
    await renderActions(paid);
    expect(
      screen.queryByText("billManager.voidRefund.actions.refundPayment"),
    ).toBeNull();
    expect(screen.queryByTestId("crypto-panel-1")).toBeNull();
  });

  it("sends on-chain payments to the crypto panel, never to the refund picker", async () => {
    mockStaff = { isStaff: false, permissions: [] };
    await renderActions(paid);
    expect(screen.getByTestId("crypto-panel-1")).toBeInTheDocument();
    expect(screen.getByTestId("crypto-panel-2")).toBeInTheDocument();
    expect(screen.queryByTestId("crypto-panel-3")).toBeNull();
    fireEvent.click(
      screen.getByText("billManager.voidRefund.actions.refundPayment"),
    );
    const options = await screen.findAllByRole("radio");
    expect(options.map((o) => (o as HTMLInputElement).value)).toEqual([
      "payment:3",
      "alternative:4",
    ]);
  });
});

describe("split payments page", () => {
  it("is read-only without bills:payment", async () => {
    asStaff("bills:read");
    const view = render(<AlternativePaymentManager billId="7" billTotal={20} />);
    expect(await screen.findByText(/Ana/)).toBeInTheDocument();
    const names = [/confirmPayment/, /rejectPayment/, /addPayment/];
    for (const name of names) {
      expect(screen.queryByText(name)).toBeNull();
    }
    asStaff("bills:read", "bills:payment");
    view.unmount();
    render(<AlternativePaymentManager billId="7" billTotal={20} />);
    await waitFor(() =>
      names.forEach((name) => expect(screen.getByText(name)).toBeInTheDocument()),
    );
    await act(async () => {});
  });
});
