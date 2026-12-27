/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor, act, fireEvent } from "@testing-library/react";

let mockGuestBillProps: Record<string, unknown> | null = null;

const mockPush = jest.fn();
jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
  useRouter: () => ({ push: mockPush }),
}));

const mockToast = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: Object.assign((...args: unknown[]) => mockToast(...args), {
    success: jest.fn(),
    error: jest.fn(),
  }),
}));

jest.mock("next/dynamic", () => {
  return {
    __esModule: true,
    default: () => {
      const MockGuestBill = (props: Record<string, unknown>) => {
        mockGuestBillProps = props;
        return <div data-testid="guest-bill" />;
      };
      MockGuestBill.displayName = "MockGuestBill";
      return MockGuestBill;
    },
  };
});

jest.mock("next/link", () => ({
  __esModule: true,
  default: ({ children, href }: { children: React.ReactNode; href: string }) => (
    <a href={href}>{children}</a>
  ),
}));

jest.mock("@nextui-org/react", () => ({
  Card: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  CardBody: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Spinner: () => <div>spinner</div>,
  Button: ({
    children,
    onPress,
  }: {
    children: React.ReactNode;
    onPress?: () => void;
  }) => (
    <button type="button" onClick={onPress}>
      {children}
    </button>
  ),
  Image: ({ alt }: { alt: string }) => <div aria-label={alt} role="img" />,
}));

jest.mock("../../../../components/navigation/PersistentGuestNav", () => {
  const MockPersistentGuestNav = () => <div data-testid="persistent-nav" />;
  MockPersistentGuestNav.displayName = "MockPersistentGuestNav";
  return MockPersistentGuestNav;
});

jest.mock("../../../../components/guest/CallWaiterButton", () => {
  const MockCallWaiterButton = () => <div data-testid="call-waiter" />;
  MockCallWaiterButton.displayName = "MockCallWaiterButton";
  return MockCallWaiterButton;
});
jest.mock("../../../../components/guest/LoyaltyEarnedCard", () => {
  const MockLoyaltyEarnedCard = () => null;
  MockLoyaltyEarnedCard.displayName = "MockLoyaltyEarnedCard";
  return MockLoyaltyEarnedCard;
});
jest.mock("../../../../components/guest/CRMSignupCard", () => {
  const MockCRMSignupCard = () => null;
  MockCRMSignupCard.displayName = "MockCRMSignupCard";
  return MockCRMSignupCard;
});

jest.mock("../../../../components/receipt/ReceiptGenerator", () => {
  const MockReceiptGenerator = () => null;
  MockReceiptGenerator.displayName = "MockReceiptGenerator";
  return MockReceiptGenerator;
});

jest.mock("../../../../components/payment/PaymentStatusChecker", () => {
  const MockPaymentStatusChecker = () => null;
  MockPaymentStatusChecker.displayName = "MockPaymentStatusChecker";
  return MockPaymentStatusChecker;
});

jest.mock("../../../../components/common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => (
    <span>{`price-${amount}`}</span>
  ),
}));

const mockSetBusinessId = jest.fn();
let mockUseRealMessages = false;

jest.mock("../../../../i18n/GuestTranslationProvider", () => ({
  GuestTranslationProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useGuestTranslation: () => ({
    t: (key: string, params?: Record<string, string | number>) => {
      if (!mockUseRealMessages) return key;
      const { translateKey } = jest.requireActual(
        "../../../../i18n/GuestTranslationProvider",
      );
      return translateKey(
        jest.requireActual("../../../../i18n/guest-messages/en.json"),
        key,
        params,
      );
    },
    currentLanguage: "en",
    setBusinessId: mockSetBusinessId,
  }),
}));

jest.mock("../../../../api/bills", () => ({
  getTableByCode: jest.fn(),
  getOpenBillByTableCode: jest.fn(),
  getBusinessByTableCode: jest.fn(),
  getBillByNumber: jest.fn(),
  getMenuByTableCode: jest.fn(),
  guestBillRef: (b: { bill_number: string; public_token?: string }) =>
    b.public_token || b.bill_number,
  tryGuestBillRef: (b: { bill_number: string; public_token?: string }) =>
    b.public_token?.trim() || b.bill_number || null,
}));

let mockOnActiveBillChange: ((hasActiveBill: boolean) => void) | null = null;
let mockOnBillEvent: (() => void) | null = null;
jest.mock("@/hooks/useGuestBillSync", () => ({
  useGuestBillSync: (opts: {
    onActiveBillChange: (v: boolean) => void;
    onBillEvent?: () => void;
  }) => {
    mockOnActiveBillChange = opts.onActiveBillChange;
    mockOnBillEvent = opts.onBillEvent ?? null;
    return { refresh: jest.fn(), connected: false };
  },
}));

jest.mock("@/api/currency", () => ({
  getGuestMenuTranslations: jest.fn().mockResolvedValue({ translations: {} }),
}));
jest.mock("@/api/orders", () => ({
  getGuestOrdersByBillNumber: jest.fn(),
  parseOrderItems: () => [],
}));

const { default: GuestBillPage } = require("./page");
const { getGuestOrdersByBillNumber } = require("@/api/orders");
const { getGuestMenuTranslations } = require("@/api/currency");
const {
  getBillByNumber,
  getBusinessByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
} = require("../../../../api/bills");

const paidBillFixture = {
  bill: {
    id: 7,
    bill_number: "B-77",
    created_at: "2026-06-06T12:00:00Z",
    subtotal: 40.0,
    tax_amount: 4.0,
    service_fee_amount: 1.8,
    total_amount: 45.8,
  },
  items: [{ name: "Steak", quantity: 1, subtotal: 40.0 }],
};

const { clearGuestReadMemory } = require("@/lib/guest/guestReadMemory");

describe("GuestBillPage — cashier-paid thank-you screen", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    clearGuestReadMemory();
    mockGuestBillProps = null;
    mockUseRealMessages = false;
    sessionStorage.clear();
    localStorage.clear();
    (getGuestOrdersByBillNumber as jest.Mock).mockResolvedValue({
      orders: [],
      total: 0,
    });
    // No payment_id params: the cashier path, not the checker path.
    window.history.replaceState({}, "", "/t/T1/bill");

    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { id: 3, business_id: 42, name: "Table 1" },
      business: { id: 42, name: "Cafe" },
      categories: [],
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: {
        id: 42,
        name: "Cafe",
        default_currency: "USD",
        display_currency: "USD",
      },
      trustpilot_enabled: false,
    });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue(paidBillFixture);
  });

  it("shows the real bill total, not $0, after pay-at-cashier", async () => {
    render(<GuestBillPage />);

    await waitFor(() => {
      expect(screen.getByTestId("guest-bill")).toBeTruthy();
      expect(mockGuestBillProps).not.toBeNull();
    }, {
      timeout: 3000,
    });

    await act(async () => {
      (
        mockGuestBillProps!.onBillPaidAtCashier as (b: unknown) => void
      )(paidBillFixture);
    });

    await waitFor(() => {
      expect(screen.getByText("bill.totalPaid")).toBeTruthy();
    }, { timeout: 3000 });

    const totalRow = screen.getByText("bill.totalPaid").closest("div")!;
    expect(totalRow.textContent).toContain("price-45.8");
    expect(totalRow.textContent).not.toContain("price-0");
  });

  it("names the tax and fee rates, and does not claim a cashier was involved", async () => {
    mockUseRealMessages = true;
    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { id: 3, business_id: 42, name: "Table 1" },
      // Changed since the bill was opened: the bill's own rates are shown.
      business: { id: 42, name: "Cafe", tax_rate: 21, service_fee_rate: 0 },
      categories: [],
    });
    const { container } = render(<GuestBillPage />);
    await waitFor(() => expect(mockGuestBillProps).not.toBeNull(), {
      timeout: 3000,
    });
    // Another phone at the table paid online; this one only sees "paid".
    await act(async () => {
      (
        mockGuestBillProps!.onBillPaidAtCashier as (b: unknown) => void
      )({
        ...paidBillFixture,
        bill: {
          ...paidBillFixture.bill,
          tax_rate: 8.875,
          service_fee_rate: 4.5,
        },
      });
    });

    expect(await screen.findByText("Tax (8.875%)")).toBeInTheDocument();
    expect(screen.getByText("Service Fee (4.5%)")).toBeInTheDocument();
    expect(screen.getByText("Bill Paid")).toBeInTheDocument();
    expect(container.textContent).not.toMatch(/cashier|[{}]/i);
  });

  it("lands on the receipt when live sync reports the bill gone after a cashier payment", async () => {
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, status: "paid" },
    });
    render(<GuestBillPage />);
    await waitFor(() => expect(screen.getByTestId("guest-bill")).toBeTruthy(), {
      timeout: 3000,
    });

    await act(async () => {
      mockOnActiveBillChange!(false);
    });

    await waitFor(() => {
      expect(screen.getByText("bill.totalPaid")).toBeTruthy();
    }, { timeout: 3000 });
    expect(getBillByNumber).toHaveBeenCalledWith("B-77");

    // Back goes to the table, not to an empty "no active bill" page.
    fireEvent.click(screen.getByText("bill.backToTable"));
    expect(mockPush).toHaveBeenCalledWith("/t/T1");
    expect(screen.getByText("bill.totalPaid")).toBeTruthy();
  });

  const showReceipt = async (bill: unknown) => {
    render(<GuestBillPage />);
    await waitFor(() => expect(mockGuestBillProps).not.toBeNull(), {
      timeout: 3000,
    });
    await act(async () => {
      (mockGuestBillProps!.onBillPaidAtCashier as (b: unknown) => void)(bill);
    });
    await screen.findByText("bill.totalPaid");
  };

  it("counts the tip that was paid at the counter", async () => {
    await showReceipt({
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, tip_amount: 2.14 },
    });
    expect(screen.getByText("bill.tip").closest("div")).toHaveTextContent("price-2.14");
    expect(screen.getByText("bill.totalPaid").closest("div")).toHaveTextContent(
      "price-47.94",
    );
  });

  it("lists a bundle, then its dishes, and the offers last", async () => {
    const line = (id: string, name: string, item_type: string, subtotal = 0) => ({
      id, name, item_type, subtotal, quantity: 1, price: subtotal, bundle_occurrence_id: "",
    });
    const inBundle = { bundle_id: 5, bundle_occurrence_id: "o1" };
    await showReceipt({
      ...paidBillFixture,
      items: [
        { ...line("a", "Sirloin", "bundle_item"), ...inBundle },
        line("b", "Ten off", "discount", -4.75),
        { ...line("c", "Lager", "bundle_item"), ...inBundle },
        line("d", "Soup", "menu_item", 5),
        { ...line("e", "Steak for two", "bundle", 47.5), ...inBundle },
      ],
    });
    const rows = screen
      .getAllByRole("listitem")
      .map((row) => row.textContent ?? "");
    expect(
      ["Soup", "Steak for two", "Sirloin", "Lager", "Ten off"].map((name) =>
        rows.findIndex((row) => row.startsWith(name)),
      ),
    ).toEqual([0, 1, 2, 3, 4]);
  });

  it("says the money went back as soon as the staff refund it", async () => {
    const paid = {
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, public_token: "tok-77", status: "paid" },
    };
    await showReceipt(paid);
    expect(screen.getByText("bill.billPaid")).toBeInTheDocument();
    expect(getBillByNumber).not.toHaveBeenCalled();
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...paid,
      bill: { ...paid.bill, refunded_amount: 45.8 },
    });
    await act(async () => mockOnBillEvent!());
    expect(
      (await screen.findAllByText("bill.billStatus.refunded")).length,
    ).toBeGreaterThan(0);
    expect(screen.queryByText("bill.billPaid")).toBeNull();
    expect(getBillByNumber).toHaveBeenCalledTimes(1);

    // The phone was locked: it asks again when the guest looks at it.
    act(() => void document.dispatchEvent(new Event("visibilitychange")));
    expect(getBillByNumber).toHaveBeenCalledTimes(2);
  });

  it("lists the extras of a paid dish, so the line adds up", async () => {
    render(<GuestBillPage />);
    await waitFor(() => expect(mockGuestBillProps).not.toBeNull(), {
      timeout: 3000,
    });
    await act(async () => {
      (mockGuestBillProps!.onBillPaidAtCashier as (b: unknown) => void)({
        ...paidBillFixture,
        items: [
          {
            name: "Steak",
            quantity: 1,
            subtotal: 43,
            options: [{ name: "Pepper sauce", price_change: 3 }],
          },
        ],
      });
    });
    expect(await screen.findByText("Pepper sauce")).toBeInTheDocument();
    expect(screen.getByText("price-3")).toBeInTheDocument();
  });

  it("offers the last bill's receipt on this phone once the table is empty", async () => {
    const token = "tok-77";
    const paid = {
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, public_token: token, status: "paid" },
    };
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue(paid);
    const first = render(<GuestBillPage />);
    await waitFor(() => expect(screen.getByTestId("guest-bill")).toBeTruthy(), {
      timeout: 3000,
    });
    first.unmount();

    // The staff closed the bill; the guest opens the page again.
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null, items: [] });
    (getBillByNumber as jest.Mock).mockResolvedValue(paid);
    render(<GuestBillPage />);
    const receipt = await screen.findByTestId("last-bill", {}, { timeout: 3000 });
    expect(receipt).toHaveTextContent("price-45.8");
    expect(getBillByNumber).toHaveBeenCalledWith(token);
    fireEvent.click(receipt);
    expect(await screen.findByText("bill.totalPaid")).toBeInTheDocument();
  });

  it.each([
    [45.8, "bill.billStatus.refunded"],
    [5.8, "bill.billStatus.partlyRefunded"],
  ])("says that %s of the last bill went back", async (refunded_amount, label) => {
    localStorage.clear();
    const paid = {
      ...paidBillFixture,
      bill: {
        ...paidBillFixture.bill,
        public_token: "tok-78",
        status: "paid",
      },
    };
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue(paid);
    const first = render(<GuestBillPage />);
    await screen.findByTestId("guest-bill", {}, { timeout: 3000 });
    first.unmount();

    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null, items: [] });
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...paid,
      bill: { ...paid.bill, refunded_amount },
    });
    render(<GuestBillPage />);
    const card = await screen.findByTestId("last-bill", {}, { timeout: 3000 });
    expect(card).toHaveTextContent(label);
    expect(card).not.toHaveTextContent("bill.billStatus.paid");

    fireEvent.click(card);
    await screen.findByText("bill.totalPaid");
    const [line] = screen
      .getAllByText("bill.billStatus.refunded")
      .filter((node) => node.tagName === "DT");
    expect(line.closest("div")).toHaveTextContent(`-price-${refunded_amount}`);
    expect(screen.queryByText("bill.billPaid")).toBeNull();
  });

  it("names the dishes on the receipt as the menu does", async () => {
    (getGuestMenuTranslations as jest.Mock).mockResolvedValue({
      translations: { menu_item: { m1: { name: "Sirloin strip steak" } } },
    });
    render(<GuestBillPage />);
    await waitFor(() => expect(mockGuestBillProps).not.toBeNull(), { timeout: 3000 });
    await act(async () => {
      (mockGuestBillProps!.onBillPaidAtCashier as (b: unknown) => void)({
        ...paidBillFixture,
        items: [
          { menu_item_id: "m1", name: "Bife de chorizo", quantity: 1, subtotal: 40 },
        ],
      });
    });
    expect(await screen.findByText("Sirloin strip steak")).toBeInTheDocument();
    expect(screen.queryByText("Bife de chorizo")).toBeNull();
  });

  it("shows no earlier bill to a phone that never saw one", async () => {
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null, items: [] });
    render(<GuestBillPage />);
    expect(await screen.findByTestId("call-waiter")).toBeInTheDocument();
    expect(getBillByNumber).not.toHaveBeenCalled();
    expect(screen.queryByTestId("last-bill")).toBeNull();
  });

  it("says a cleared table's bill was closed, not that an order was cancelled", async () => {
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, status: "voided" },
    });
    render(<GuestBillPage />);
    await waitFor(() => expect(screen.getByTestId("guest-bill")).toBeTruthy(), {
      timeout: 3000,
    });
    mockToast.mockClear();
    await act(async () => {
      mockOnActiveBillChange!(false);
    });
    await waitFor(() => expect(screen.queryByTestId("guest-bill")).toBeNull());
    expect(mockToast.mock.calls.map(([text]) => text)).toEqual([
      "bill.billClosedMessage",
    ]);
  });

  it("says the order was cancelled when that emptied the bill", async () => {
    (getGuestOrdersByBillNumber as jest.Mock).mockResolvedValue({
      orders: [{ id: 5, status: "cancelled", cancelled_by_guest: true }],
      total: 1,
    });
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, status: "voided" },
    });
    render(<GuestBillPage />);
    await waitFor(() => expect(screen.getByTestId("guest-bill")).toBeTruthy(), {
      timeout: 3000,
    });
    // The waiter card must not lie over the bill's dialogs (z-50).
    expect(screen.getByTestId("call-waiter").parentElement!.className).not.toMatch(/z-/);
    mockToast.mockClear();
    await act(async () => {
      mockOnActiveBillChange!(false);
    });
    await waitFor(() => expect(screen.queryByTestId("guest-bill")).toBeNull());
    expect(mockToast.mock.calls.map(([text]) => text)).toEqual(["orders.cancelled"]);
  });

  it("still clears the bill when live sync reports it gone and it was not paid", async () => {
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, status: "cancelled" },
    });
    render(<GuestBillPage />);
    await waitFor(() => expect(screen.getByTestId("guest-bill")).toBeTruthy(), {
      timeout: 3000,
    });

    await act(async () => {
      mockOnActiveBillChange!(false);
    });

    await waitFor(() => {
      expect(screen.queryByTestId("guest-bill")).toBeNull();
    }, { timeout: 3000 });
    expect(screen.queryByText("bill.totalPaid")).toBeNull();
  });

  it("looks the bill up once while in flight and drops a stale result after a new bill opens", async () => {
    let resolveLookup: (value: unknown) => void = () => {};
    (getBillByNumber as jest.Mock).mockImplementation(
      () => new Promise((resolve) => { resolveLookup = resolve; }),
    );
    render(<GuestBillPage />);
    await waitFor(() => expect(screen.getByTestId("guest-bill")).toBeTruthy(), {
      timeout: 3000,
    });

    // Sync fires twice (SSE + poll) before the lookup resolves.
    await act(async () => {
      mockOnActiveBillChange!(false);
      mockOnActiveBillChange!(false);
    });
    expect(getBillByNumber).toHaveBeenCalledTimes(1);

    // A new bill opens on the table before the old lookup resolves.
    const newBill = {
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, id: 8, bill_number: "B-78", total_amount: 12 },
    };
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue(newBill);
    await act(async () => {
      mockOnActiveBillChange!(true);
    });
    await waitFor(() => {
      expect(
        (mockGuestBillProps?.bill as { bill?: { bill_number?: string } } | undefined)
          ?.bill?.bill_number,
      ).toBe("B-78");
    }, { timeout: 3000 });

    // The old bill's lookup now reports it paid: it must not replace the new bill.
    await act(async () => {
      resolveLookup({ ...paidBillFixture, bill: { ...paidBillFixture.bill, status: "paid" } });
    });
    expect(screen.queryByText("bill.totalPaid")).toBeNull();
    expect(screen.getByTestId("guest-bill")).toBeTruthy();
  });

  it("keeps the guest's receipt while the next guests open and pay their bill", async () => {
    render(<GuestBillPage />);
    await waitFor(() => expect(mockGuestBillProps).not.toBeNull(), {
      timeout: 3000,
    });
    await act(async () => {
      (mockGuestBillProps!.onBillPaidAtCashier as (b: unknown) => void)(
        paidBillFixture,
      );
    });
    const theirs = {
      ...paidBillFixture,
      bill: { ...paidBillFixture.bill, id: 8, bill_number: "B-88", total_amount: 99 },
    };
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue(theirs);
    (getBillByNumber as jest.Mock).mockResolvedValue({
      ...theirs,
      bill: { ...theirs.bill, status: "paid" },
    });
    await act(async () => mockOnActiveBillChange!(true));
    await act(async () => mockOnActiveBillChange!(false));
    expect(screen.getByText("#B-77")).toBeInTheDocument();
    expect(screen.queryByText("#B-88")).toBeNull();
  });
});
