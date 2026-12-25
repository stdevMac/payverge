/** @jest-environment jsdom */
import React from "react";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";

const mockPush = jest.fn();
jest.mock("next/navigation", () => ({
  useParams: () => ({ tableCode: "T1" }),
  useRouter: () => ({ push: mockPush }),
}));

jest.mock("next/dynamic", () => {
  const MockGuestBill = () => <div data-testid="guest-bill" />;
  MockGuestBill.displayName = "MockGuestBill";

  return {
    __esModule: true,
    default: () => MockGuestBill,
  };
});

jest.mock("next/link", () => ({
  __esModule: true,
  default: ({
    children,
    href,
  }: {
    children: React.ReactNode;
    href: string;
  }) => <a href={href}>{children}</a>,
}));

jest.mock("@nextui-org/react", () => ({
  Card: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  CardBody: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  Spinner: () => <div>spinner</div>,
  Button: ({
    children,
    onPress,
  }: {
    children: React.ReactNode;
    onPress?: () => void;
  }) => (
    <button type="button" onClick={() => onPress?.()}>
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
let mockConfirmedSplitShareId: number | undefined = 42;
jest.mock("../../../../components/payment/PaymentStatusChecker", () => {
  const MockPaymentStatusChecker = ({
    paymentId,
    onPaymentConfirmed,
    onNotPaid,
  }: {
    paymentId: string;
    onNotPaid?: () => void;
    onPaymentConfirmed?: (paymentDetails: {
      totalPaid: number;
      tipAmount: number;
      paymentMethod: string;
      transactionId: string;
      splitShareId?: number;
    }) => void;
  }) => (
    <div data-testid="payment-status-checker">
      <span>{paymentId}</span>
      <button onClick={onNotPaid}>report not paid</button>
      <button
        type="button"
        onClick={() =>
          onPaymentConfirmed?.({
            totalPaid: 12.5,
            tipAmount: 1,
            paymentMethod: "paypal",
            transactionId: paymentId,
            splitShareId: mockConfirmedSplitShareId,
          })
        }
      >
        confirm split share
      </button>
      <button
        type="button"
        onClick={() =>
          onPaymentConfirmed?.({
            totalPaid: 12.5,
            tipAmount: 1,
            paymentMethod: "paypal",
            transactionId: paymentId,
          })
        }
      >
        confirm full bill
      </button>
    </div>
  );
  MockPaymentStatusChecker.displayName = "MockPaymentStatusChecker";

  return MockPaymentStatusChecker;
});

const mockSetBusinessId = jest.fn();
jest.mock("../../../../i18n/GuestTranslationProvider", () => ({
  GuestTranslationProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useGuestTranslation: () => ({
    t: (key: string, vars?: Record<string, unknown>) => {
      if (vars?.tableCode != null) return `${key}-${vars.tableCode}`;
      if (vars?.seconds != null) return `${key}-${vars.seconds}`;
      return key;
    },
    currentLanguage: "en",
    // Stable identity — loadTableData lists setBusinessId in its deps; a new
    // jest.fn() every render would re-fire the load effect in a tight loop.
    setBusinessId: mockSetBusinessId,
  }),
}));

jest.mock("../../../../api/bills", () => {
  class RateLimitCooldownError extends Error {
    retryAfterSeconds: number;
    constructor(retryAfterSeconds: number) {
      super("Request is rate limited");
      this.name = "RateLimitCooldownError";
      this.retryAfterSeconds = retryAfterSeconds;
    }
  }
  return {
    getTableByCode: jest.fn(),
    getOpenBillByTableCode: jest.fn(),
    getBusinessByTableCode: jest.fn(),
    getBillByNumber: jest.fn(),
    getMenuByTableCode: jest.fn(),
    guestBillRef: (b: { bill_number: string; public_token?: string }) =>
      b.public_token || b.bill_number,
    tryGuestBillRef: (b: { bill_number: string; public_token?: string }) =>
      b.public_token?.trim() || b.bill_number || null,
    RateLimitCooldownError,
    parseRetryAfterSeconds: (error: unknown, fallback = 5) => {
      const data = (error as { response?: { data?: { retry_after?: number } } })
        ?.response?.data;
      if (data?.retry_after != null) return Number(data.retry_after);
      return fallback;
    },
  };
});

jest.mock("../../../../api/splitting", () => ({
  SplittingAPI: {
    releaseHeldShare: jest.fn().mockResolvedValue({
      success: true,
      state: {},
      share: { id: 42, status: "released" },
    }),
  },
}));

let mockActiveBillChange: ((hasActiveBill: boolean) => void) | undefined;
jest.mock("@/hooks/useGuestBillSync", () => ({
  useGuestBillSync: (options: {
    onActiveBillChange: (hasActiveBill: boolean) => void;
  }) => {
    mockActiveBillChange = options.onActiveBillChange;
    return { refresh: jest.fn(), connected: false };
  },
}));

const { default: GuestBillPage } = require("./page");
const {
  getBillByNumber,
  getBusinessByTableCode,
  getOpenBillByTableCode,
  getTableByCode,
  RateLimitCooldownError,
} = require("../../../../api/bills");
const { SplittingAPI } = require("../../../../api/splitting");
const { clearGuestReadMemory } = require("@/lib/guest/guestReadMemory");

beforeEach(() => clearGuestReadMemory());

describe("GuestBillPage", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment_id=pay_123&payment_method=paypal&bill_token=B42-opaque",
    );

    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { id: 3, business_id: 42, name: "Table 1" },
      business: { id: 42, name: "Cafe" },
      categories: [],
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: { id: 42, name: "Cafe", default_currency: "USD", display_currency: "USD" },
      trustpilot_enabled: false,
    });
    (getOpenBillByTableCode as jest.Mock).mockRejectedValue(
      new Error("no open bill"),
    );
    (getBillByNumber as jest.Mock).mockResolvedValue({
      bill: { bill_number: "B42-opaque", total_amount: 50, paid_amount: 50 },
      items: [],
    });
  });

  it("keeps the payment status checker visible when the open bill is already gone on return", async () => {
    render(<GuestBillPage />);

    await waitFor(() => {
      expect(getTableByCode).toHaveBeenCalledWith("T1", "en");
      expect(getBusinessByTableCode).toHaveBeenCalledWith("T1", {
        recent: true,
      });
      expect(getOpenBillByTableCode).toHaveBeenCalledWith("T1");
      expect(screen.getByTestId("payment-status-checker")).toHaveTextContent("pay_123");
    });
  });

  it("ignores stale stored payment state for a different bill token", async () => {
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billId: 99,
        billToken: "OTHER-BILL",
        paymentId: "pay_stale",
        method: "paypal",
        amount: 19,
        tipAmount: 1,
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=success&method=paypal&bill_token=B42-opaque",
    );

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(getTableByCode).toHaveBeenCalledWith("T1", "en");
      expect(getBusinessByTableCode).toHaveBeenCalledWith("T1", {
        recent: true,
      });
      expect(getOpenBillByTableCode).toHaveBeenCalledWith("T1");
    });

    expect(screen.queryByTestId("payment-status-checker")).toBeNull();
  });

  it("keeps the live bill open after a split-share plugin return is confirmed", async () => {
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billToken: "B42-opaque",
        paymentId: "pay_split",
        method: "paypal",
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=success&method=paypal&bill_token=B42-opaque",
    );
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
      bill: {
        bill_number: "B42-opaque",
        status: "partial",
        total_amount: 50,
        paid_amount: 12.5,
      },
      items: [],
    });

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(screen.getByTestId("payment-status-checker")).toHaveTextContent(
        "pay_split",
      );
    });

    const openBillCallsBeforeConfirm = (getOpenBillByTableCode as jest.Mock).mock.calls.length;
    fireEvent.click(screen.getByText("confirm split share"));

    await waitFor(() => {
      expect(screen.queryByTestId("payment-status-checker")).toBeNull();
    });
    expect((getOpenBillByTableCode as jest.Mock).mock.calls.length).toBeGreaterThan(
      openBillCallsBeforeConfirm,
    );
    expect(screen.queryByText("bill.thankYouTitle")).toBeNull();
    expect(getBillByNumber).not.toHaveBeenCalled();
    expect(sessionStorage.getItem("payverge_payment")).toBeNull();
  });

  it("releases a held split share when a redirect plugin payment is cancelled", async () => {
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billToken: "B42-opaque",
        paymentId: "pay_split_cancelled",
        method: "paypal",
        splitShareId: 42,
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=cancelled&method=paypal&bill_token=B42-opaque",
    );

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(SplittingAPI.releaseHeldShare).toHaveBeenCalledWith("B42-opaque", 42);
    });
    expect(sessionStorage.getItem("payverge_payment")).toBeNull();
  });

  it("matches the stored payment even when an old link still names the bill number", async () => {
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billToken: "B42-opaque",
        paymentId: "pay_1",
        method: "paypal",
        splitShareId: 42,
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=cancelled&method=paypal&bill_number=B-1001",
    );

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(SplittingAPI.releaseHeldShare).toHaveBeenCalledWith("B42-opaque", 42);
    });
  });

  it("tells the guest a failed payment did not go through and frees their share", async () => {
    const error = jest.spyOn(toast, "error").mockReturnValue("id");
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billToken: "B42-opaque",
        paymentId: "pay_failed",
        method: "paypal",
        splitShareId: 42,
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=failed&method=paypal&bill_token=B42-opaque",
    );

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(SplittingAPI.releaseHeldShare).toHaveBeenCalledWith("B42-opaque", 42);
    });
    expect(error).toHaveBeenCalledWith("payment.errors.billNotPayable");
    expect(sessionStorage.getItem("payverge_payment")).toBeNull();
    expect(screen.queryByTestId("payment-status-checker")).toBeNull();
    error.mockRestore();
  });

  it.each([
    ["failed", "split_not_open"],
    ["cancelled", "split_not_open"],
    ["failed", "split_share_conflict"],
  ])(
    "adds no error when a %s payment left no share to release (%s)",
    async (status, code) => {
      const error = jest.spyOn(toast, "error").mockReturnValue("id");
      (SplittingAPI.releaseHeldShare as jest.Mock).mockRejectedValueOnce(
        Object.assign(new Error("refused"), {
          response: { status: 400, data: { code, error: "refused" } },
        }),
      );
      sessionStorage.setItem(
        "payverge_payment",
        JSON.stringify({
          billToken: "B42-opaque",
          paymentId: "pay_c",
          method: "paypal",
          splitShareId: 42,
        }),
      );
      window.history.replaceState(
        {},
        "",
        `/t/T1/bill?payment=${status}&method=paypal&bill_token=B42-opaque`,
      );

      render(<GuestBillPage />);

      // Mount, plus the reload that runs after the release settled.
      const loads = status === "failed" ? 3 : 2;
      await waitFor(() => {
        expect(
          (getOpenBillByTableCode as jest.Mock).mock.calls.length,
        ).toBeGreaterThanOrEqual(loads);
      });
      expect(SplittingAPI.releaseHeldShare).toHaveBeenCalledTimes(1);
      expect(error).not.toHaveBeenCalledWith("bill.splitReleaseFailed");
      jest.restoreAllMocks();
    },
  );

  it("says so when the cancelled share could not be released", async () => {
    const error = jest.spyOn(toast, "error").mockReturnValue("id");
    jest.spyOn(console, "error").mockImplementation(() => {});
    (SplittingAPI.releaseHeldShare as jest.Mock).mockRejectedValueOnce(
      new Error("offline"),
    );
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billToken: "B42-opaque",
        paymentId: "pay_c",
        method: "paypal",
        splitShareId: 42,
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=cancelled&method=paypal&bill_token=B42-opaque",
    );

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(error).toHaveBeenCalledWith("bill.splitReleaseFailed");
    });
    await waitFor(() => {
      expect(
        (getOpenBillByTableCode as jest.Mock).mock.calls.length,
      ).toBeGreaterThan(1);
    });
    jest.restoreAllMocks();
  });

  it("confirms the payment even when its receipt cannot be loaded", async () => {
    const success = jest.spyOn(toast, "success").mockReturnValue("id");
    jest.spyOn(console, "error").mockImplementation(() => {});
    (getBillByNumber as jest.Mock).mockReset();
    (getBillByNumber as jest.Mock).mockRejectedValue(new Error("offline"));

    render(<GuestBillPage />);
    // The page swaps its view once loading ends: press the button that stays.
    await screen.findByTestId("bill-load-failed");
    fireEvent.click(screen.getByText("confirm full bill"));

    await waitFor(() => expect(success).toHaveBeenCalledTimes(1));
    expect(success.mock.calls[0][0]).toContain("payment.paymentSuccess");
    expect(success.mock.calls[0][0]).toContain("12.50");
    expect(getBillByNumber).toHaveBeenCalledTimes(2);
    jest.restoreAllMocks();
  });
});

describe("GuestBillPage transient table load", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    window.history.replaceState({}, "", "/t/T1/bill");
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: { id: 42, name: "Cafe" },
      trustpilot_enabled: false,
    });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
      bill: {
        bill_number: "B99",
        status: "open",
        total_amount: 5.82,
        paid_amount: 0,
      },
      items: [],
    });
  });

  it("does not treat a network miss as table-not-found", async () => {
    (getTableByCode as jest.Mock).mockRejectedValue({
      code: "ERR_NETWORK",
      message: "Network Error",
    });

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(screen.getByText("errors.networkError")).toBeInTheDocument();
    });
    expect(screen.queryByText("errors.tableNotFound")).toBeNull();
    expect(
      screen.queryByText("errors.tableNotFoundDescription-T1"),
    ).toBeNull();
  });

  it("retries a one-shot table 404 and renders the live bill", async () => {
    (getTableByCode as jest.Mock)
      .mockRejectedValueOnce({ response: { status: 404 } })
      .mockResolvedValue({
        table: { id: 3, business_id: 42, name: "Table 1", table_code: "T1" },
        business: { id: 42, name: "Cafe" },
        categories: [],
      });

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(getTableByCode).toHaveBeenCalledTimes(2);
    });
    expect(screen.queryByText("errors.tableNotFound")).toBeNull();
    expect(
      screen.queryByText("errors.tableNotFoundDescription-T1"),
    ).toBeNull();
  });

  it("retries a 200 with an empty body instead of rendering Mesa No Encontrada", async () => {
    // An edge/proxy hiccup answers 200 with no body: axios resolves with an
    // empty `data`, so the load never rejects and the 404 retry never fires.
    (getTableByCode as jest.Mock)
      .mockResolvedValueOnce(undefined)
      .mockResolvedValue({
        table: { id: 3, business_id: 42, name: "Table 1", table_code: "T1" },
        business: { id: 42, name: "Cafe" },
        categories: [],
      });

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(getTableByCode).toHaveBeenCalledTimes(2);
    });
    expect(screen.queryByText("errors.tableNotFound")).toBeNull();
    expect(
      screen.queryByText("errors.tableNotFoundDescription-T1"),
    ).toBeNull();
  });

  it("never claims the code is missing without a confirmed 404", async () => {
    (getTableByCode as jest.Mock).mockResolvedValue(undefined);

    render(<GuestBillPage />);

    await waitFor(() => {
      expect(screen.getByText("errors.networkError")).toBeInTheDocument();
    });
    expect(screen.queryByText("errors.tableNotFound")).toBeNull();
    expect(
      screen.queryByText("errors.tableNotFoundDescription-T1"),
    ).toBeNull();
  });
});

describe("GuestBillPage 429 cooldown (REV-4)", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    window.history.replaceState({}, "", "/t/T1/bill");
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: {
        id: 42,
        name: "Cafe",
        default_currency: "USD",
        display_currency: "USD",
      },
      trustpilot_enabled: false,
    });
  });

  it(
    "shows localized countdown card on 429 and auto-retries when timer hits 0",
    async () => {
      (getTableByCode as jest.Mock)
        .mockRejectedValueOnce(new RateLimitCooldownError(1))
        .mockResolvedValue({
          table: { id: 3, business_id: 42, name: "Table 1" },
          business: { id: 42, name: "Cafe" },
          categories: [],
        });
      (getOpenBillByTableCode as jest.Mock)
        .mockRejectedValueOnce(new RateLimitCooldownError(1))
        .mockResolvedValue({
          bill: {
            bill_number: "B99",
            public_token: "tok-99",
            status: "open",
            total_amount: 20,
            paid_amount: 0,
          },
          items: [],
        });

      render(<GuestBillPage />);

      await waitFor(() => {
        expect(
          screen.getByTestId("bill-rate-limit-cooldown"),
        ).toBeInTheDocument();
      });
      expect(screen.getByText("errors.billBusyTitle")).toBeInTheDocument();
      expect(screen.getByTestId("bill-rate-limit-countdown")).toHaveTextContent(
        /errors\.billBusyRetryIn-/,
      );

      await waitFor(
        () => {
          expect(screen.queryByTestId("bill-rate-limit-cooldown")).toBeNull();
        },
        { timeout: 4000 },
      );
      expect(
        (getTableByCode as jest.Mock).mock.calls.length,
      ).toBeGreaterThanOrEqual(2);
    },
    10000,
  );

  it(
    "stops auto-retry after the cap and shows manual-retry-only state",
    async () => {
      (getTableByCode as jest.Mock).mockRejectedValue(
        new RateLimitCooldownError(1),
      );
      (getOpenBillByTableCode as jest.Mock).mockRejectedValue(
        new RateLimitCooldownError(1),
      );

      render(<GuestBillPage />);

      await waitFor(() => {
        expect(
          screen.getByTestId("bill-rate-limit-cooldown"),
        ).toBeInTheDocument();
      });

      // Wall-clock: 3 auto windows of 1s + load fan-out. Poll until manual-only.
      await waitFor(
        () => {
          const el = screen.queryByTestId("bill-rate-limit-cooldown");
          expect(el).not.toBeNull();
          expect(el).toHaveAttribute("data-manual-only", "true");
        },
        { timeout: 12000 },
      );
      expect(screen.queryByTestId("bill-rate-limit-countdown")).toBeNull();
      expect(
        screen.getByTestId("bill-rate-limit-manual-only"),
      ).toBeInTheDocument();

      const callsAtCap = (getTableByCode as jest.Mock).mock.calls.length;
      await new Promise((r) => setTimeout(r, 1500));
      expect((getTableByCode as jest.Mock).mock.calls.length).toBe(callsAtCap);
    },
    20000,
  );
});

describe("GuestBillPage after a redirected split-share payment", () => {
  const openBill = {
    bill: {
      bill_number: "B42-opaque",
      status: "partial",
      total_amount: 50,
      paid_amount: 37.5,
    },
    items: [],
  };

  beforeEach(() => {
    jest.clearAllMocks();
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({
        billToken: "B42-opaque",
        paymentId: "pay_split",
        method: "paypal",
      }),
    );
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment=success&method=paypal&bill_token=B42-opaque",
    );
    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { id: 3, business_id: 42, name: "Table 1" },
      business: { id: 42, name: "Cafe" },
      categories: [],
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: { id: 42, name: "Cafe", default_currency: "USD", display_currency: "USD" },
      trustpilot_enabled: false,
    });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue(openBill);
  });
  afterEach(() => jest.restoreAllMocks());

  it("confirms the paid share with its amount", async () => {
    const success = jest.spyOn(toast, "success").mockReturnValue("id");
    render(<GuestBillPage />);
    fireEvent.click(await screen.findByText("confirm split share"));

    await waitFor(() => expect(success).toHaveBeenCalledTimes(1));
    expect(success.mock.calls[0][0]).toContain("bill.splitShareSettled");
    expect(success.mock.calls[0][0]).toContain("12.50");
    expect(await screen.findByTestId("guest-bill")).toBeInTheDocument();
  });

  it("shows the thank-you page when the share closed the bill", async () => {
    (getBillByNumber as jest.Mock).mockResolvedValue({
      bill: { ...openBill.bill, status: "paid", paid_amount: 50 },
      items: [],
    });
    render(<GuestBillPage />);
    await screen.findByTestId("guest-bill");

    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
    fireEvent.click(await screen.findByText("confirm split share"));

    expect(await screen.findByText("bill.thankYouTitle")).toBeInTheDocument();
    expect(getBillByNumber).toHaveBeenCalledWith("B42-opaque");
    expect(screen.queryByText("bill.noActiveBill")).toBeNull();
  });
});

describe("GuestBillPage when the bill lookup fails", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    sessionStorage.clear();
    window.history.replaceState({}, "", "/t/T1/bill");
    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { id: 3, business_id: 42, name: "Table 1" },
      business: { id: 42, name: "Cafe" },
      categories: [],
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: { id: 42, name: "Cafe", default_currency: "USD", display_currency: "USD" },
      trustpilot_enabled: false,
    });
  });

  it("offers a retry instead of claiming there is no active bill", async () => {
    (getOpenBillByTableCode as jest.Mock).mockRejectedValue(
      Object.assign(new Error("boom"), { response: { status: 500 } }),
    );
    render(<GuestBillPage />);

    expect(await screen.findByTestId("bill-load-failed")).toBeInTheDocument();
    expect(screen.queryByText("bill.noActiveBill")).toBeNull();

    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
      bill: { bill_number: "B99", status: "open", total_amount: 20, paid_amount: 0 },
      items: [],
    });
    fireEvent.click(screen.getByText("errors.tableNotFoundRetry"));
    expect(await screen.findByTestId("guest-bill")).toBeInTheDocument();
  });

  describe("and the bill then closes", () => {
    const bill = {
      bill_number: "B99",
      public_token: "tok-99",
      status: "open",
      total_amount: 20,
      paid_amount: 0,
    };

    // A refresh fails while the bill is on screen: the bill stays.
    async function renderWithFailedRefresh() {
      (getOpenBillByTableCode as jest.Mock).mockResolvedValueOnce({
        bill,
        items: [],
      });
      render(<GuestBillPage />);
      await screen.findByTestId("guest-bill");
      (getOpenBillByTableCode as jest.Mock).mockRejectedValue(
        Object.assign(new Error("boom"), { response: { status: 500 } }),
      );
      act(() => mockActiveBillChange?.(true));
      await waitFor(() =>
        expect(getOpenBillByTableCode).toHaveBeenCalledTimes(2),
      );
      await screen.findByTestId("guest-bill");
    }

    it("says there is no active bill once live sync confirms it", async () => {
      await renderWithFailedRefresh();
      (getBillByNumber as jest.Mock).mockResolvedValue({
        bill: { ...bill, status: "cancelled" },
        items: [],
      });
      act(() => mockActiveBillChange?.(false));

      expect(await screen.findByText("bill.noActiveBill")).toBeInTheDocument();
      expect(screen.queryByTestId("bill-load-failed")).toBeNull();
    });

    it.each(["open", "partial"])(
      "says the bill was moved while it is still %s elsewhere",
      async (status) => {
        await renderWithFailedRefresh();
        (getBillByNumber as jest.Mock).mockResolvedValue({
          bill: { ...bill, status },
          items: [],
        });
        act(() => mockActiveBillChange?.(false));

        expect(await screen.findByText("bill.movedTitle")).toBeInTheDocument();
        expect(screen.getByText("bill.movedDescription")).toBeInTheDocument();
        expect(screen.queryByText("bill.noActiveBill")).toBeNull();
        // New dishes would go to the old table.
        expect(screen.queryByText("bill.browseMenu")).toBeNull();
      },
    );

    it("shows the receipt, then returns to the table, once staff settle it", async () => {
      await renderWithFailedRefresh();
      (getBillByNumber as jest.Mock).mockResolvedValue({
        bill: { ...bill, status: "paid", paid_amount: 20 },
        items: [],
      });
      act(() => mockActiveBillChange?.(false));
      fireEvent.click(await screen.findByText("bill.backToTable"));

      expect(mockPush).toHaveBeenCalledWith("/t/T1");
      expect(screen.queryByTestId("bill-load-failed")).toBeNull();
    });
  });

  it("lists offers and the dishes of a bundle as such once the bill is paid", async () => {
    window.history.replaceState({}, "", "/t/T1/bill");
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
      bill: {
        bill_number: "B42-opaque",
        public_token: "B42-opaque",
        status: "open",
        total_amount: 50,
        paid_amount: 0,
      },
      items: [],
    });
    render(<GuestBillPage />);
    await waitFor(() => expect(mockActiveBillChange).toBeDefined());
    const line = (extra: object) => ({
      id: String(Math.random()),
      quantity: 1,
      price: 0,
      subtotal: 0,
      options: [],
      ...extra,
    });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
    (getBillByNumber as jest.Mock).mockResolvedValue({
      bill: {
        bill_number: "B42-opaque",
        status: "paid",
        total_amount: 50,
        paid_amount: 50,
      },
      items: [
        line({ name: "Lunch", item_type: "bundle", bundle_id: 1, bundle_occurrence_id: "o", subtotal: 55 }),
        line({ name: "Cake", item_type: "bundle_item", parent_bundle_id: 1, bundle_occurrence_id: "o" }),
        line({ name: "Ten off", item_type: "discount", subtotal: -5 }),
      ],
    });
    await act(async () => {});
    act(() => mockActiveBillChange?.(false));

    expect(await screen.findByText("bill.includedInBundle")).toBeInTheDocument();
    expect(screen.queryByText(/1\s*×\s*Ten off/)).not.toBeInTheDocument();
  });

  it.each([
    ["an online payment", undefined],
    ["a split share", 42],
  ])("clears the error once %s settles the bill", async (_name, splitShareId) => {
    mockConfirmedSplitShareId = splitShareId;
    window.history.replaceState(
      {},
      "",
      "/t/T1/bill?payment_id=pay_1&payment_method=paypal&bill_token=B42-opaque",
    );
    (getOpenBillByTableCode as jest.Mock).mockRejectedValue(
      Object.assign(new Error("boom"), { response: { status: 500 } }),
    );
    (getBillByNumber as jest.Mock).mockResolvedValue({
      bill: {
        bill_number: "B42-opaque",
        status: "paid",
        total_amount: 50,
        paid_amount: 50,
      },
      items: [],
    });
    render(<GuestBillPage />);
    await screen.findByTestId("bill-load-failed");

    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({ bill: null });
    fireEvent.click(await screen.findByText("confirm split share"));
    fireEvent.click(await screen.findByText("bill.backToTable"));

    expect(mockPush).toHaveBeenCalledWith("/t/T1");
    expect(screen.queryByTestId("bill-load-failed")).toBeNull();
    mockConfirmedSplitShareId = 42;
  });
});

describe("GuestBillPage reloaded while a payment is pending", () => {
  const RETURN_URL =
    "/t/T1/bill?payment=success&method=stripe&bill_token=B42-opaque";
  const leaveForProvider = (billToken = "B42-opaque") =>
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({ paymentId: "pay_1", method: "stripe", billToken }),
    );
  const openAt = (url: string) => {
    window.history.replaceState({}, "", url);
    return render(<GuestBillPage />);
  };
  const checker = () => screen.queryByTestId("payment-status-checker");

  beforeEach(() => {
    jest.clearAllMocks();
    sessionStorage.clear();
    (getTableByCode as jest.Mock).mockResolvedValue({
      table: { id: 3, business_id: 42, name: "Table 1" },
      business: { id: 42, name: "Cafe" },
      categories: [],
    });
    (getBusinessByTableCode as jest.Mock).mockResolvedValue({
      business: { id: 42, name: "Cafe", default_currency: "USD", display_currency: "USD" },
      trustpilot_enabled: false,
    });
    (getOpenBillByTableCode as jest.Mock).mockResolvedValue({
      bill: {
        public_token: "B42-opaque",
        bill_number: "B42-opaque",
        status: "open",
        total_amount: 50,
        paid_amount: 0,
      },
      items: [],
    });
  });
  afterEach(() => {
    jest.restoreAllMocks();
    sessionStorage.clear();
  });

  it("goes on checking that payment instead of only offering to pay again", async () => {
    leaveForProvider();
    const first = openAt(RETURN_URL);
    await waitFor(() => expect(checker()).toHaveTextContent("pay_1"));
    expect(window.location.search).toBe("");
    first.unmount();

    openAt("/t/T1/bill");
    await waitFor(() => expect(checker()).toHaveTextContent("pay_1"));
  });

  it("also does so when the provider's link carried the payment id", async () => {
    const first = openAt(
      "/t/T1/bill?payment_id=pay_9&payment_method=paypal&bill_token=B42-opaque",
    );
    await waitFor(() => expect(checker()).toHaveTextContent("pay_9"));
    first.unmount();
    openAt("/t/T1/bill");
    await waitFor(() => expect(checker()).toHaveTextContent("pay_9"));
  });

  it("does not claim a payment when the guest came back without paying", async () => {
    leaveForProvider();
    openAt("/t/T1/bill");
    await screen.findByTestId("guest-bill");
    expect(checker()).toBeNull();
  });

  it("does not check a payment that belongs to another bill", async () => {
    sessionStorage.setItem(
      "payverge_payment",
      JSON.stringify({ paymentId: "pay_1", method: "stripe", billToken: "OTHER", returnedAt: Date.now() }),
    );
    openAt("/t/T1/bill");
    await screen.findByTestId("guest-bill");
    expect(checker()).toBeNull();
  });

  it("stops after half an hour, or once the payment was refused", async () => {
    leaveForProvider();
    const first = openAt(RETURN_URL);
    await waitFor(() => expect(checker()).not.toBeNull());
    first.unmount();
    const now = Date.now();
    const clock = jest.spyOn(Date, "now").mockReturnValue(now + 31 * 60 * 1000);
    const late = openAt("/t/T1/bill");
    await screen.findByTestId("guest-bill");
    expect(checker()).toBeNull();
    expect(sessionStorage.getItem("payverge_payment")).toBeNull();
    late.unmount();
    clock.mockRestore();

    leaveForProvider();
    const second = openAt(RETURN_URL);
    fireEvent.click(await screen.findByText("report not paid"));
    second.unmount();
    openAt("/t/T1/bill");
    await screen.findByTestId("guest-bill");
    expect(checker()).toBeNull();
  });

  it.each([
    ["throws", () => { throw new DOMException("insecure", "SecurityError"); }],
    ["is null", () => null],
  ])("shows the bill when browser storage %s", async (_name, get) => {
    jest.spyOn(console, "error").mockImplementation(() => {});
    const originals = (["localStorage", "sessionStorage"] as const).map(
      (key) => [key, Object.getOwnPropertyDescriptor(window, key)] as const,
    );
    for (const [key] of originals) {
      Object.defineProperty(window, key, { configurable: true, get });
    }
    try {
      openAt("/t/T1/bill").unmount();
      openAt(RETURN_URL);
      expect(await screen.findByTestId("guest-bill")).toBeInTheDocument();
    } finally {
      cleanup();
      for (const [key, original] of originals) {
        if (original) Object.defineProperty(window, key, original);
      }
    }
  });
});
