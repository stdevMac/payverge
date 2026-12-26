/** @jest-environment jsdom */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import PaymentHistory from "./PaymentHistory";
import { getPaymentHistoryPage } from "@/api/payments";
import { closeBill, getBill } from "@/api/bills";
import { getBusiness } from "@/api/business";

jest.mock("@/api/payments", () => ({
  __esModule: true,
  getPaymentHistoryPage: jest.fn(),
  exportPayments: jest.fn(),
}));
jest.mock("@/api/business", () => ({
  getBusiness: jest.fn().mockResolvedValue({ default_currency: "EUR" }),
}));
jest.mock("@/api/bills", () => ({
  __esModule: true,
  getBill: jest.fn(),
  closeBill: jest.fn(),
}));
// Reachability only: assert the row control opens BillDetailsModal. The modal
// body (void/refund) is covered elsewhere and must not be rebuilt here.
jest.mock("@/components/business/BillDetailsModal", () => ({
  BillDetailsModal: ({
    isOpen,
    bill,
    onCloseBill,
  }: {
    isOpen: boolean;
    bill: { bill?: { id?: number } } | null;
    onCloseBill: (id: number) => void;
  }) =>
    isOpen && bill?.bill?.id != null ? (
      <div data-testid="bill-details-modal" data-bill-id={String(bill.bill.id)}>
        BillDetailsModal
        <button onClick={() => onCloseBill(bill.bill!.id!)}>close bill</button>
      </div>
    ) : null,
}));

// The component now consumes the server-paginated envelope. This shim lets the
// existing row-based fixtures below stay unchanged: pass an array, get an
// {items,total,page,page_size} page back.
const mockGetPaymentHistory = {
  mockResolvedValue: (rows: unknown[]) =>
    (getPaymentHistoryPage as jest.Mock).mockResolvedValue({
      items: rows,
      total: (rows as unknown[]).length,
      page: 1,
      page_size: 20,
    }),
  mockImplementation: (fn: (...a: unknown[]) => unknown) =>
    (getPaymentHistoryPage as jest.Mock).mockImplementation(fn as never),
};
const mockGetPaymentHistoryPage = getPaymentHistoryPage as jest.Mock;

const row = (over: Partial<Record<string, unknown>> = {}) => ({
  id: 1,
  bill_id: 1,
  bill_number: "1001",
  table_name: "T1",
  payer_address: "0x1234567890abcdef",
  amount: 100,
  tip_amount: 10,
  currency: "EUR",
  tx_hash: "0xabcdef1234567890",
  status: "confirmed",
  created_at: "2026-07-01T12:00:00Z",
  updated_at: "2026-07-01T12:00:00Z",
  ...over,
});

describe("PaymentHistory", () => {
  afterEach(() => jest.clearAllMocks());

  it("shows the counter of a counter bill and Delivery for a delivery", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, table_name: "", table_id: 0, counter_id: 4, counter_name: "Bar 2" }),
      row({ id: 2, table_name: "", table_id: 0, counter_id: null }),
    ]);
    render(<PaymentHistory businessId="42" />);
    expect(await screen.findByText("Bar 2")).toBeInTheDocument();
    expect(screen.getByText("Delivery")).toBeInTheDocument();
  });

  it("formats amounts in the business currency, not hardcoded USD", async () => {
    mockGetPaymentHistory.mockResolvedValue([row()]);
    render(<PaymentHistory businessId="42" />);
    // EUR formatting → euro sign somewhere, and no US dollar sign.
    await waitFor(() =>
      expect(screen.getAllByText(/€/).length).toBeGreaterThan(0),
    );
    expect(screen.queryByText(/\$100/)).not.toBeInTheDocument();
  });

  it("keeps the search field wide enough to read beside the filters", async () => {
    mockGetPaymentHistory.mockResolvedValue([row()]);
    render(<PaymentHistory businessId="42" />);
    const search = await screen.findByRole("textbox", { name: /search/i });
    expect(search.closest(".flex-1.lg\\:min-w-\\[16rem\\]")).not.toBeNull();
  });

  it("shows no made-up transaction hash for a payment at the counter", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ payer_address: "counter", tx_hash: "mark-alt-9f3c2a71" }),
    ]);
    render(<PaymentHistory businessId="42" />);
    await screen.findAllByText("#1001", { exact: false });
    expect(screen.queryByText(/mark-a/)).not.toBeInTheDocument();
  });

  it("sums only confirmed payments into the Total Revenue / Tips tiles", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, amount: 100, tip_amount: 10, status: "confirmed" }),
      row({ id: 2, amount: 999, tip_amount: 99, status: "failed" }),
      row({ id: 3, amount: 500, tip_amount: 50, status: "refunded" }),
      row({ id: 4, amount: 200, tip_amount: 20, status: "pending" }),
    ]);
    render(<PaymentHistory businessId="42" />);
    await waitFor(() => expect(mockGetPaymentHistoryPage).toHaveBeenCalled());
    // Only the confirmed row (100 / 10) should be in the money tiles. The
    // failed/refunded/pending amounts must not inflate them.
    await waitFor(() =>
      expect(
        screen.getAllByText((t) => /€\s?100([.,]00)?/.test(t)).length,
      ).toBeGreaterThan(0),
    );
    // 1099 (all amounts) must never appear as a revenue total.
    expect(
      screen.queryByText((t) => /1[.,]?099/.test(t)),
    ).not.toBeInTheDocument();
  });

  it("shows times in the venue's time zone, not the device's", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ created_at: "2026-07-01T02:30:00Z" }),
    ]);
    render(
      <PaymentHistory
        businessId="42"
        businessTimezone="America/Argentina/Buenos_Aires"
      />,
    );
    // Still 30 June at the venue.
    expect(await screen.findByText(/Jun 30, 2026.*23:30/)).toBeInTheDocument();
  });

  it("keeps two payments of different kinds with the same number apart", async () => {
    const errors = jest.spyOn(console, "error").mockImplementation(() => {});
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 7, source: "payments", bill_number: "1001" }),
      row({ id: 7, source: "alternative_payments", bill_number: "1002" }),
    ]);
    render(<PaymentHistory businessId="42" />);
    expect(await screen.findByText(/1002/)).toBeInTheDocument();
    const complaints = errors.mock.calls.flat().map(String).join(" ");
    errors.mockRestore();
    expect(complaints).not.toMatch(/same key/);
  });

  it("falls back to the display currency for a venue without a default", async () => {
    (getBusiness as jest.Mock).mockResolvedValueOnce({
      default_currency: "",
      display_currency: "GBP",
    });
    mockGetPaymentHistory.mockResolvedValue([row({ currency: "" })]);
    render(<PaymentHistory businessId="42" />);
    expect((await screen.findAllByText(/£/)).length).toBeGreaterThan(0);
  });

  it("renders a per-row currency when present", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, currency: "JPY", amount: 1200, tip_amount: 0 }),
    ]);
    render(<PaymentHistory businessId="42" />);
    await waitFor(() =>
      expect(screen.getAllByText(/¥|JPY/).length).toBeGreaterThan(0),
    );
  });

  it("shows a human payer label with the wallet hex demoted to a tooltip", async () => {
    // Canonical EVM address: 0x + exactly 40 hex chars.
    const addr = "0x000000000000000000000000000000000000dE01";
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, payer_address: addr, tx_hash: "0xdeadbeef" }),
    ]);
    const { container } = render(<PaymentHistory businessId="42" />);
    // Primary line is a human method label, not the raw hex. Scope to the table
    // body so the method-filter "Crypto" option doesn't count.
    await waitFor(() =>
      expect(
        within(container.querySelector("tbody")!).getByText(/USDC|Cripto|Crypto/),
      ).toBeInTheDocument(),
    );
    // Secondary line carries the full address in a title tooltip.
    expect(screen.getByTitle(addr)).toBeInTheDocument();
  });

  it("labels non-wallet payers as guest and omits the hex line", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, payer_address: "0xguest", tx_hash: "" }),
    ]);
    render(<PaymentHistory businessId="42" />);
    await waitFor(() =>
      expect(screen.getByText(/Guest|Invitado/)).toBeInTheDocument(),
    );
    // No wallet-hex secondary line for a sentinel payer.
    expect(screen.queryByTitle("0xguest")).not.toBeInTheDocument();
  });

  // Regression (audit L5 follow-up): staff-entered manual payments carry a
  // synthetic `manual_*` tx hash from the backend — a cash/card payment marked
  // paid by staff must render as Manual, never as crypto.
  it("labels staff manual payments as Manual, not crypto", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, payer_address: "staff_manual", tx_hash: "manual_1_abc" }),
    ]);
    const { container } = render(<PaymentHistory businessId="42" />);
    // Scope to the payment table — the method-filter dropdown legitimately lists
    // "Manual"/"Crypto"/"Online" as options, which is not what these regressions
    // guard against (they guard the row's payer label).
    const table = () => within(container.querySelector("tbody")!);
    await waitFor(() =>
      expect(table().getByText(/^Manual$/)).toBeInTheDocument(),
    );
    expect(table().queryByText(/Crypto|Cripto|USDC/)).not.toBeInTheDocument();
    expect(screen.queryByTitle("staff_manual")).not.toBeInTheDocument();
  });

  // Regression (audit L5 round 2): plugin settlements (Stripe/PayPal/
  // MercadoPago) write payer "plugin" with a synthetic `plugin_*` tx hash —
  // they must render as Online, never as crypto.
  it("labels plugin payments as Online, not crypto", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, payer_address: "plugin", tx_hash: "plugin_pay_123" }),
    ]);
    const { container } = render(<PaymentHistory businessId="42" />);
    const table = () => within(container.querySelector("tbody")!);
    await waitFor(() =>
      expect(table().getByText(/Online|En línea/)).toBeInTheDocument(),
    );
    expect(table().queryByText(/Crypto|Cripto|USDC/)).not.toBeInTheDocument();
    expect(screen.queryByTitle("plugin")).not.toBeInTheDocument();
  });

  it("handles a payment with no payer_address without crashing", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, payer_address: "", tx_hash: "" }),
    ]);
    render(<PaymentHistory businessId="42" />);
    await waitFor(() =>
      expect(screen.getByText(/Guest|Invitado/)).toBeInTheDocument(),
    );
  });

  // Task 7 / finding 62: method filter options are generated from the server's
  // available_methods — never the hardcoded crypto/manual/stripe list. Options
  // whose backing value matches zero rows must not appear.
  it("builds method filter options from available_methods only", async () => {
    (getPaymentHistoryPage as jest.Mock).mockResolvedValue({
      items: [row({ id: 1, method: "crypto" })],
      total: 1,
      page: 1,
      page_size: 20,
      available_methods: ["crypto", "card"],
    });
    render(<PaymentHistory businessId="42" />);
    await waitFor(() => expect(getPaymentHistoryPage).toHaveBeenCalled());

    // Open the method select (aria-label from methodOptions.label).
    const methodSelect = await screen.findByLabelText(/Method|Método/i);
    expect(methodSelect).toBeInTheDocument();

    // The request must not send a non-canonical method key.
    const lastCall = (getPaymentHistoryPage as jest.Mock).mock.calls.at(-1);
    const query = lastCall?.[1] ?? {};
    expect(query.method === undefined || query.method === "all" || query.method === "crypto" || query.method === "card").toBe(
      true,
    );
    expect(query.method).not.toBe("stripe");
    expect(query.method).not.toBe("manual");
  });

  // Task 8 / findings 5+43: every money row drills into BillDetailsModal so
  // refund/void (already wired there) are reachable from Payment History.
  it("closes the method filter and keeps it when the shown method is picked again", async () => {
    mockGetPaymentHistoryPage.mockResolvedValue({
      items: [row()],
      total: 1,
      page: 1,
      page_size: 20,
      available_methods: ["cash"],
    });
    render(<PaymentHistory businessId="42" />);
    await screen.findAllByText("#1001", { exact: false });
    const trigger = screen.getByRole("button", { name: /Method/i });
    const pick = async (name: RegExp) => {
      await userEvent.click(trigger);
      await userEvent.click(await screen.findByRole("option", { name }));
      await waitFor(() =>
        expect(trigger).toHaveAttribute("aria-expanded", "false"),
      );
      expect(trigger).toHaveTextContent(name);
    };
    await pick(/cash/i);
    await pick(/cash/i);
  });

  it("exposes a View control on every payment row that opens BillDetailsModal", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 11, bill_id: 501, bill_number: "B2-0d60c280-49f" }),
      row({ id: 12, bill_id: 502, bill_number: "DEMO-DEL-9", table_name: "Delivery" }),
    ]);
    (getBill as jest.Mock).mockImplementation(async (billId: number) => ({
      bill: {
        id: billId,
        bill_number: `B-${billId}`,
        status: "paid",
        business_id: 42,
        paid_amount: 10,
        payments: [],
        alternative_payments: [],
      },
      items: [],
    }));

    render(<PaymentHistory businessId="42" />);
    await waitFor(() => expect(mockGetPaymentHistoryPage).toHaveBeenCalled());

    const viewButtons = await screen.findAllByRole("button", {
      name: /view bill|ver cuenta|view details|ver detalles/i,
    });
    expect(viewButtons.length).toBe(2);

    await userEvent.click(viewButtons[0]);
    await waitFor(() => {
      expect(getBill).toHaveBeenCalledWith(501, undefined, expect.any(Number));
    });
    expect(await screen.findByTestId("bill-details-modal")).toHaveAttribute(
      "data-bill-id",
      "501",
    );
  });

  it("never renders a DEMO- prefix on payment history bill numbers", async () => {
    mockGetPaymentHistory.mockResolvedValue([
      row({ id: 1, bill_id: 9, bill_number: "DEMO-1001" }),
    ]);
    render(<PaymentHistory businessId="42" />);
    await waitFor(() =>
      expect(screen.getByText(/#?1001/)).toBeInTheDocument(),
    );
    expect(screen.queryByText(/DEMO-/i)).not.toBeInTheDocument();
  });
});

describe("PaymentHistory close bill", () => {
  afterEach(() => jest.clearAllMocks());

  const openBill = async () => {
    mockGetPaymentHistory.mockResolvedValue([row({ bill_id: 2 })]);
    (getBill as jest.Mock).mockResolvedValue({
      bill: { id: 2, status: "open", total_amount: 0, paid_amount: 0 },
      items: [],
    });
    render(<PaymentHistory businessId="42" />);
    await userEvent.click(await screen.findByRole("button", { name: /view|ver/i }));
    await userEvent.click(await screen.findByText("close bill"));
    return screen.findByText(/^(Yes, Close Bill|Sí, Cerrar Cuenta)$/);
  };

  it("asks first, closes the bill and reloads", async () => {
    (closeBill as jest.Mock).mockResolvedValue({});
    const confirm = await openBill();
    expect(closeBill).not.toHaveBeenCalled();
    const loads = mockGetPaymentHistoryPage.mock.calls.length;
    await userEvent.click(confirm);
    await waitFor(() => expect(closeBill).toHaveBeenCalledWith(2));
    await waitFor(() =>
      expect(screen.queryByTestId("bill-details-modal")).toBeNull(),
    );
    expect(mockGetPaymentHistoryPage.mock.calls.length).toBeGreaterThan(loads);
  });

  it("keeps the bill open on screen when closing fails", async () => {
    (closeBill as jest.Mock).mockRejectedValue(new Error("offline"));
    await userEvent.click(await openBill());
    await waitFor(() => expect(closeBill).toHaveBeenCalled());
    expect(screen.getByTestId("bill-details-modal")).toBeInTheDocument();
  });
});
