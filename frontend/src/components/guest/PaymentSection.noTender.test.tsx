/** @jest-environment jsdom */
/**
 * With no way to pay from the phone, the guest is told where to pay. A payment
 * method that appears later must show up without a reload.
 */
import fs from "fs";
import path from "path";
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import toast from "react-hot-toast";
import PaymentSection from "@/components/guest/PaymentSection";
import { paymentPluginAPI } from "@/api/plugins";

jest.mock("next/dynamic", () => ({
  __esModule: true,
  default: () => () => null,
}));

jest.mock("@/api/plugins", () => ({
  paymentPluginAPI: {
    getBusinessPaymentPlugins: jest.fn(),
    createPluginPayment: jest.fn(),
    getPluginPaymentStatus: jest.fn(),
  },
}));

// `t` must keep its identity, as the real one does: a new one per render would
// reload the payment methods by itself and hide the bug.
jest.mock("@/i18n/GuestTranslationProvider", () => {
  const translation = { t: (key: string) => key, currentLanguage: "en" };
  return { useGuestTranslation: () => translation };
});

jest.mock("@/components/common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => <span>{amount}</span>,
}));

jest.mock("@/components/payment/PaymentProcessor", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/payment/CrossChainPayment", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/payment/PaymentStatusChecker", () => ({
  __esModule: true,
  default: () => null,
}));

const baseProps = {
  billId: 1,
  billToken: "tok",
  businessId: 1,
  amount: 20,
  businessName: "Cafe",
  businessAddress: "0xabc",
  tipAddress: "0xdef",
  tableCode: "T1",
  defaultCurrency: "USD",
  displayCurrency: "USD",
  onPaymentComplete: jest.fn(),
  onCashierPayment: jest.fn(),
};

jest.mock("react-hot-toast", () => {
  const toast = { success: jest.fn(), error: jest.fn() };
  return { __esModule: true, default: toast, toast };
});
jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));

const getPlugins = paymentPluginAPI.getBusinessPaymentPlugins as jest.Mock;
const closed = { plugins: [], counter_settlement_ready: false };
const open = { plugins: [], counter_settlement_ready: true };

const renderClosed = async () => {
  getPlugins.mockResolvedValue(closed);
  render(<PaymentSection {...baseProps} />);
  await act(async () => {});
  expect(screen.getByTestId("guest-no-tender")).toBeInTheDocument();
};
const advance = (ms: number) =>
  act(async () => {
    await jest.advanceTimersByTimeAsync(ms);
  });

beforeEach(() => {
  jest.useFakeTimers();
  jest.clearAllMocks();
});
afterEach(() => {
  jest.useRealTimers();
});

it("offers the cashier by itself once the register is open, then stops asking", async () => {
  await renderClosed();
  getPlugins.mockResolvedValue(open);

  await advance(20_000);

  expect(screen.queryByTestId("guest-no-tender")).toBeNull();
  expect(screen.getByText("bill.cashier")).toBeInTheDocument();

  const calls = getPlugins.mock.calls.length;
  await advance(120_000);
  expect(getPlugins).toHaveBeenCalledTimes(calls);
});

it("checks as soon as the guest returns to the page", async () => {
  await renderClosed();
  getPlugins.mockResolvedValue(open);

  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"));
  });

  expect(screen.getByText("bill.cashier")).toBeInTheDocument();
});

it("lets the guest check with a button", async () => {
  await renderClosed();
  getPlugins.mockResolvedValue(open);

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "paymentStatus.refreshStatus" }));
  });

  expect(screen.getByText("bill.cashier")).toBeInTheDocument();
});

it("says nothing when a background check fails", async () => {
  await renderClosed();
  getPlugins.mockRejectedValue(new Error("offline"));

  await advance(20_000);

  expect(getPlugins.mock.calls.length).toBeGreaterThan(1);
  expect(toast.error).not.toHaveBeenCalledWith("payment.methodsLoadError");
  expect(screen.getByTestId("guest-no-tender")).toBeInTheDocument();
});

it("offers no tip while there is nothing to pay with here", async () => {
  await renderClosed();
  expect(screen.queryByText("bill.addTip")).toBeNull();
});

it("leaves the whole bill to the guest's own button when nothing can be paid here", async () => {
  getPlugins.mockResolvedValue(closed);
  const askForBill = jest.fn(({ primary, counterReady }) => (
    <button type="button">{`ask ${primary} ${counterReady}`}</button>
  ));
  const { rerender } = render(
    <PaymentSection {...baseProps} onCashierPayment={undefined} askForBill={askForBill} />,
  );
  await act(async () => {});
  expect(screen.getByRole("button", { name: "ask true false" })).toBeInTheDocument();
  expect(screen.queryByTestId("guest-no-tender")).toBeNull();

  // The register opens: still that one button, no cashier option beside it.
  getPlugins.mockResolvedValue(open);
  await advance(20_000);
  rerender(
    <PaymentSection {...baseProps} onCashierPayment={undefined} askForBill={askForBill} />,
  );
  expect(screen.getByRole("button", { name: "ask true true" })).toBeInTheDocument();
  expect(screen.queryByText("bill.cashier")).toBeNull();
});

it("tells a guest with a share what to say, and reports that nothing can be paid here", async () => {
  getPlugins.mockResolvedValue(closed);
  const onNoTenderChange = jest.fn();
  render(
    <PaymentSection
      {...baseProps}
      splitShareId={3}
      noTenderMessage="Your share: 20. Tell your server."
      onNoTenderChange={onNoTenderChange}
    />,
  );
  await act(async () => {});
  expect(screen.getByTestId("guest-no-tender")).toHaveTextContent(
    "Your share: 20. Tell your server.",
  );
  expect(onNoTenderChange).toHaveBeenLastCalledWith(true);

  getPlugins.mockResolvedValue(open);
  await advance(20_000);
  expect(onNoTenderChange).toHaveBeenLastCalledWith(false);
});

it("tells the guest where to pay in every language, not about registers or processors", () => {
  const dir = path.resolve(__dirname, "../../i18n/guest-messages");
  const read = (locale: string) =>
    JSON.parse(fs.readFileSync(path.join(dir, `${locale}.json`), "utf8")).payment
      .noTenderAvailable as string;
  expect(read("en")).toBe("Ready to pay? Pay your server or at the counter.");
  expect(read("es")).toBe(
    "¿Listo para pagar? Paga a quien te atiende o en el mostrador.",
  );
  expect(read("es-AR")).toBe(
    "¿Listo para pagar? Pagale a quien te atiende o en el mostrador.",
  );
  const texts = fs
    .readdirSync(dir)
    .filter((file) => /^[a-zA-Z-]+\.json$/.test(file))
    .map((file) => read(file.replace(".json", "")));
  expect(texts).toHaveLength(21);
  for (const text of texts) {
    expect(text).not.toMatch(/register|processor|procesador|\bcaja\b|processeur/i);
  }
});
