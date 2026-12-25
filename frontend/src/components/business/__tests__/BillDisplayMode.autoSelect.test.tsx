/** @jest-environment jsdom */
/**
 * D1 / L2-27: Pantalla de Facturas detail rail must load the default bill
 * instead of spinning forever.
 *
 * Blocker #3: the auto-select effect self-aborted when `detailLoading` (or a
 * state `hasAutoSelected` flip) sat in the effect deps — handleViewBill set
 * loading true, re-ran the effect, cleanup aborted the fetch, and
 * hasAutoSelected blocked retry. Production uses a ref latch + deps that omit
 * detailLoading, plus a request-id gate on handleViewBill.
 *
 * Revert-proof (DOM): re-adding `detailLoading` to the effect deps makes
 * getBill abort and this suite fail — closeDetailPanel never appears.
 * Pure `shouldAutoSelectBillDetail` unit tests alone are not sufficient.
 *
 * The mocked getBill honors the AbortSignal exactly like the axios path does,
 * so an aborted request rejects with a CanceledError instead of resolving.
 */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";

const mockGetBill = jest.fn();

jest.mock("@/api/bills", () => ({
  ...jest.requireActual("@/api/bills"),
  getBill: (...args: unknown[]) => mockGetBill(...args),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));

jest.mock("@/components/business/BillItemEditor", () => ({
  BillItemEditor: ({
    billId,
    onItemsChanged,
  }: {
    billId: number;
    onItemsChanged: () => void;
  }) => <button onClick={onItemsChanged}>change items of {billId}</button>,
}));

// Needs a QueryClientProvider; irrelevant to the auto-select contract.
jest.mock("@/components/business/BillRecordPayment", () => ({
  BillRecordPayment: () => null,
}));

jest.mock("@/api/currency", () => ({
  formatCurrency: (value: number) => `$${value}`,
}));

import BillDisplayMode from "@/components/business/BillDisplayMode";
import type { Bill } from "@/api/bills";

const openBill: Bill = {
  id: 77,
  business_id: 42,
  table_id: 7,
  bill_number: "B-AUTOSELECT",
  notes: "",
  items: "[]",
  subtotal: 10,
  tax_amount: 0,
  service_fee_amount: 0,
  total_amount: 10,
  paid_amount: 0,
  tip_amount: 0,
  currency: "USD",
  status: "open",
  settlement_address: "0x",
  tipping_address: "0x",
  created_at: new Date(Date.now() - 5 * 60_000).toISOString(),
  updated_at: new Date().toISOString(),
  physical_item_quantity: 1,
} as Bill;

beforeEach(() => {
  jest.clearAllMocks();
  mockGetBill.mockImplementation(
    (_billId: number, signal?: AbortSignal) =>
      new Promise((resolve, reject) => {
        const timer = setTimeout(
          () => resolve({ bill: openBill, items: [], history: [] }),
          10,
        );
        signal?.addEventListener("abort", () => {
          clearTimeout(timer);
          const err = new Error("canceled") as Error & { code?: string };
          err.name = "CanceledError";
          err.code = "ERR_CANCELED";
          reject(err);
        });
      }),
  );
});

it("loads the default selection instead of aborting its own fetch", async () => {
  render(
    <BillDisplayMode
      bills={[openBill]}
      orders={{}}
      onExit={jest.fn()}
      onCloseBill={jest.fn()}
      onCreateBill={jest.fn()}
      onBillUpdated={jest.fn()}
      businessId={42}
      tString={(key: string) => key}
      currency="USD"
    />,
  );

  await waitFor(() => expect(mockGetBill).toHaveBeenCalledWith(77, expect.anything()));

  // The detail rail only renders once selectedBill is populated — proof the
  // auto-select fetch actually resolved rather than being cancelled.
  await waitFor(() =>
    expect(
      screen.getByLabelText("display.closeDetailPanelAria"),
    ).toBeInTheDocument(),
  );

  // Spinner must clear — stuck detailLoading was the L2-27 symptom ("spins forever").
  expect(document.querySelector('[data-testid="bill-detail-spinner"]')).toBeNull();
  expect(screen.queryByRole("status")).toBeNull();

  // And it must not have been torn down by the effect's own cleanup.
  const signal = mockGetBill.mock.calls[0][1] as AbortSignal;
  expect(signal.aborted).toBe(false);
});

it("lists the extras that make a line cost more", async () => {
  mockGetBill.mockResolvedValue({
    bill: openBill,
    items: [
      {
        id: "1",
        name: "Margherita",
        quantity: 1,
        price: 10,
        subtotal: 12,
        options: [{ id: "x", name: "Extra cheese", price_change: 2 }],
      },
    ],
    history: [],
  });
  render(
    <BillDisplayMode
      bills={[openBill]}
      orders={{}}
      onExit={jest.fn()}
      onCloseBill={jest.fn()}
      onCreateBill={jest.fn()}
      onBillUpdated={jest.fn()}
      businessId={42}
      tString={(key: string) => key}
      currency="USD"
    />,
  );
  expect(await screen.findByText(/\+ Extra cheese \(\+\$2/)).toBeInTheDocument();
});

it("leaves browser key combinations alone and keeps the plain shortcuts", async () => {
  const onCloseBill = jest.fn();
  const onCreateBill = jest.fn();
  render(
    <BillDisplayMode
      bills={[openBill]}
      orders={{}}
      onExit={jest.fn()}
      onCloseBill={onCloseBill}
      onCreateBill={onCreateBill}
      onBillUpdated={jest.fn()}
      businessId={42}
      tString={(key: string) => key}
      currency="USD"
    />,
  );
  await screen.findByLabelText("display.closeDetailPanelAria");

  // fireEvent returns false when the handler called preventDefault.
  expect(fireEvent.keyDown(document.body, { key: "c", ctrlKey: true })).toBe(true);
  expect(fireEvent.keyDown(document.body, { key: "c", metaKey: true })).toBe(true);
  expect(fireEvent.keyDown(document.body, { key: "n", metaKey: true })).toBe(true);
  expect(onCloseBill).not.toHaveBeenCalled();
  expect(onCreateBill).not.toHaveBeenCalled();

  fireEvent.keyDown(document.body, { key: "n" });
  expect(onCreateBill).toHaveBeenCalledTimes(1);
  // The bill still has money left to pay, so C must not try to close it.
  fireEvent.keyDown(document.body, { key: "c" });
  expect(onCloseBill).not.toHaveBeenCalled();
});

it("closes a fully paid open bill with the C shortcut", async () => {
  const onCloseBill = jest.fn();
  const paidBill = { ...openBill, paid_amount: openBill.total_amount } as Bill;
  mockGetBill.mockResolvedValue({ bill: paidBill, items: [], history: [] });
  render(
    <BillDisplayMode
      bills={[paidBill]}
      orders={{}}
      onExit={jest.fn()}
      onCloseBill={onCloseBill}
      onCreateBill={jest.fn()}
      onBillUpdated={jest.fn()}
      businessId={42}
      tString={(key: string) => key}
      currency="USD"
    />,
  );
  await screen.findByLabelText("display.closeDetailPanelAria");
  fireEvent.keyDown(document.body, { key: "c" });
  expect(onCloseBill).toHaveBeenCalledWith(paidBill.id);
});

describe("a bill that does not load", () => {
  const second = { ...openBill, id: 78, bill_number: "B-78" } as Bill;
  const show = async () => {
    mockGetBill.mockImplementation((id: number) =>
      id === 77
        ? Promise.resolve({ bill: openBill, items: [], history: [] })
        : Promise.reject(new Error("offline")),
    );
    render(
      <BillDisplayMode
        bills={[openBill, second]}
        orders={{}}
        onExit={jest.fn()}
        onCloseBill={jest.fn()}
        onCreateBill={jest.fn()}
        onBillUpdated={jest.fn()}
        businessId={42}
        tString={(key: string) => key}
        currency="USD"
      />,
    );
    await screen.findByLabelText("display.closeDetailPanelAria");
  };

  it("does not leave the previous bill open", async () => {
    await show();
    const toastError = jest.spyOn(toast, "error").mockReturnValue("");
    // Arrow down moves the selection from the first bill to the second.
    fireEvent.keyDown(document.body, { key: "ArrowDown" });
    await waitFor(() =>
      expect(mockGetBill).toHaveBeenCalledWith(78, undefined),
    );
    await waitFor(() =>
      expect(
        screen.queryByLabelText("display.closeDetailPanelAria"),
      ).toBeNull(),
    );
    expect(toastError).toHaveBeenCalledWith("messages.viewBillError");
  });
});

it("keeps the bill staff moved on to when an edit answers late", async () => {
  const second = { ...openBill, id: 78, bill_number: "B-78" } as Bill;
  const details = (bill: Bill) => ({ bill, items: [], history: [] });
  let answerLate: (value: unknown) => void = () => {};
  mockGetBill.mockImplementation((id: number) =>
    Promise.resolve(details(id === 77 ? openBill : second)),
  );
  render(
    <BillDisplayMode
      bills={[openBill, second]}
      orders={{}}
      onExit={jest.fn()}
      onCloseBill={jest.fn()}
      onCreateBill={jest.fn()}
      onBillUpdated={jest.fn()}
      businessId={42}
      tString={(key: string) => key}
      currency="USD"
    />,
  );
  await screen.findByLabelText("display.closeDetailPanelAria");
  fireEvent.keyDown(document.body, { key: "e" });
  mockGetBill.mockImplementationOnce(
    () => new Promise((resolve) => (answerLate = resolve)),
  );
  fireEvent.click(await screen.findByText("change items of 77"));
  fireEvent.keyDown(document.body, { key: "ArrowDown" });
  await waitFor(() => expect(mockGetBill).toHaveBeenCalledWith(78, undefined));
  await screen.findByLabelText("display.closeDetailPanelAria");
  await act(async () => answerLate(details(openBill)));
  fireEvent.keyDown(document.body, { key: "e" });
  expect(await screen.findByText("change items of 78")).toBeInTheDocument();
});

const display = (bills: Bill[]) => (
  <BillDisplayMode
    bills={bills}
    orders={{}}
    onExit={jest.fn()}
    onCloseBill={jest.fn()}
    onCreateBill={jest.fn()}
    onBillUpdated={jest.fn()}
    businessId={42}
    tString={(key: string) => key}
    currency="USD"
  />
);

it("starts with the list where the details would cover it", async () => {
  const wide = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    ...wide(query),
    matches: query.includes("max-width: 1279"),
  })) as typeof window.matchMedia;
  try {
    render(display([openBill]));
    await act(async () => {});
    expect(mockGetBill).not.toHaveBeenCalled();
  } finally {
    window.matchMedia = wide;
  }
});

it("keeps counting the room while a search finds nothing", async () => {
  render(display([openBill]));
  await screen.findByLabelText("display.closeDetailPanelAria");
  fireEvent.change(screen.getByLabelText("display.searchPlaceholder"), {
    target: { value: "zzzz" },
  });
  expect(screen.getAllByText("display.emptySearch")).toHaveLength(3);
  expect(screen.queryByText("display.emptyAttention")).toBeNull();
  expect(
    screen.getByText("display.stats.open").nextElementSibling,
  ).toHaveTextContent("1");
});

it("lists everything the total is made of", async () => {
  const bill = { ...openBill, total_amount: 15, loyalty_discount: 1 } as Bill;
  mockGetBill.mockResolvedValue({
    bill,
    items: [],
    history: [
      {
        id: 1,
        event_type: "order.approved",
        order_number: "9",
        details: { delivery_linked: true, items_count: 2 },
        created_at: openBill.created_at,
      },
    ],
    delivery_fee: 4,
    driver_tip: 2,
  });
  render(display([bill]));
  const amount = async (key: string) =>
    (await screen.findByText(key)).nextElementSibling;
  expect(await amount("deliveryFee")).toHaveTextContent("$4");
  expect(await amount("driverTip")).toHaveTextContent("$2");
  expect(await amount("loyaltyDiscount")).toHaveTextContent("-$1");
  expect(
    screen.getByText("history.events.orderApprovedAlreadyBilledDescription"),
  ).toBeInTheDocument();
});
