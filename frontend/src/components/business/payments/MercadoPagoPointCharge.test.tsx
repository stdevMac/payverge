/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import toast from "react-hot-toast";

import { MercadoPagoPointCharge } from "./MercadoPagoPointCharge";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const mockCharge = jest.fn();
const mockOrderStatus = jest.fn();
jest.mock("@/api/plugins", () => ({
  mercadoPagoPointAPI: {
    listTerminals: jest.fn().mockResolvedValue({
      terminals: [{ id: "T1", external_pos_id: "Bar", operating_mode: "PDV" }],
    }),
    charge: (...args: unknown[]) => mockCharge(...args),
    orderStatus: (...args: unknown[]) => mockOrderStatus(...args),
    cancelOrder: jest.fn(),
    setTerminalMode: jest.fn(),
  },
  paymentPluginAPI: {
    getBusinessPaymentPlugins: jest.fn().mockResolvedValue({
      plugins: [{ name: "mercadopago", is_active: true }],
    }),
  },
}));

const client = () =>
  new QueryClient({ defaultOptions: { queries: { retry: false } } });

const onPaymentSettled = jest.fn();

const charge = (queryClient: QueryClient, remainingAmount: number) => (
  <QueryClientProvider client={queryClient}>
    <MercadoPagoPointCharge
      businessId={1}
      billId={42}
      remainingAmount={remainingAmount}
      currency="ARS"
      onPaymentSettled={onPaymentSettled}
    />
  </QueryClientProvider>
);

async function startCharge(queryClient: QueryClient) {
  const view = render(charge(queryClient, 25));
  fireEvent.click(await screen.findByTestId("mp-point-charge-open"));
  const confirm = await screen.findByTestId("mp-point-confirm");
  await waitFor(() => expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
  await screen.findByText("ORD_1");
  return view;
}

/** The plain Error the axiosInstance interceptor rejects with. */
function sanitizedError(status: number, data: Record<string, unknown>) {
  return Object.assign(new Error(String(data.error ?? "")), {
    status,
    response: { status, data },
  });
}

describe("MercadoPagoPointCharge", () => {
  beforeEach(() => {
    (toast.error as jest.Mock).mockClear();
    (toast.success as jest.Mock).mockClear();
    onPaymentSettled.mockClear();
    mockCharge.mockReset().mockResolvedValue({ order_id: "ORD_1" });
    mockOrderStatus
      .mockReset()
      .mockResolvedValue({ order_id: "ORD_1", status: "pending" });
  });

  it("asks what 12.500 means instead of charging twelve pesos", async () => {
    render(charge(client(), 50000));
    fireEvent.click(await screen.findByTestId("mp-point-charge-open"));
    const amount = await screen.findByTestId("mp-point-amount");
    fireEvent.change(amount, { target: { value: "12.500" } });
    const confirm = screen.getByTestId("mp-point-confirm");
    fireEvent.click(confirm);
    expect(mockCharge).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /did you mean/i }));
    await waitFor(() => expect(confirm).toBeEnabled());
    fireEvent.click(confirm);
    await waitFor(() => expect(mockCharge).toHaveBeenCalled());
    expect(JSON.stringify(mockCharge.mock.calls[0])).toContain("12500");
  });

  it("keeps tracking the terminal charge when the balance changes", async () => {
    const queryClient = client();
    const view = await startCharge(queryClient);
    view.rerender(charge(queryClient, 10));
    expect(screen.getByText("ORD_1")).toBeInTheDocument();
    expect(screen.queryByTestId("mp-point-confirm")).toBeNull();
  });

  it("starts a new charge after a finished one", async () => {
    mockOrderStatus.mockResolvedValue({ order_id: "ORD_1", status: "failed" });
    await startCharge(client());
    await screen.findByText("mercadoPagoPoint.status.failed");
    fireEvent.click(screen.getByTestId("mp-point-charge-open"));
    expect(await screen.findByTestId("mp-point-confirm")).toBeInTheDocument();
    expect(screen.queryByText("ORD_1")).toBeNull();
  });

  it("waits for the payment to be on the bill before saying it is completed", async () => {
    mockOrderStatus.mockResolvedValue({ order_id: "ORD_1", status: "recording" });
    const queryClient = client();
    await startCharge(queryClient);
    await screen.findByText("mercadoPagoPoint.status.recording");
    expect(onPaymentSettled).not.toHaveBeenCalled();
    expect(screen.queryByTestId("mp-point-cancel-order")).toBeNull();

    mockOrderStatus.mockResolvedValue({ order_id: "ORD_1", status: "completed" });
    await queryClient.refetchQueries({ queryKey: ["mercadopago-point-order"] });
    await screen.findByText("mercadoPagoPoint.status.completed");
    expect(onPaymentSettled).toHaveBeenCalledTimes(1);
  });

  it("says when the money was sent back", async () => {
    mockOrderStatus.mockResolvedValue({ order_id: "ORD_1", status: "refunded" });
    await startCharge(client());
    await screen.findByText("mercadoPagoPoint.status.refunded");
    expect(onPaymentSettled).not.toHaveBeenCalled();
  });

  async function failCharge(error: unknown) {
    mockCharge.mockRejectedValue(error);
    render(charge(client(), 25));
    fireEvent.click(await screen.findByTestId("mp-point-charge-open"));
    const confirm = await screen.findByTestId("mp-point-confirm");
    await waitFor(() => expect(confirm).toBeEnabled());
    fireEvent.click(confirm);
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
  }

  it("resumes the charge already pending for the bill", async () => {
    await failCharge(
      sanitizedError(409, {
        error: "A Mercado Pago charge is already pending for this bill",
        code: "CONFLICT",
        order_id: "ORD_EXISTING",
      }),
    );
    expect(await screen.findByText("ORD_EXISTING")).toBeInTheDocument();
    expect(toast.error).toHaveBeenCalledWith(
      "mercadoPagoPoint.errors.pendingConflict",
    );
  });

  it("reloads the bill when it owes less than the amount", async () => {
    await failCharge(
      sanitizedError(409, {
        error: "English text",
        code: "mercadopago_balance_changed",
        balance_cents: 1050,
      }),
    );
    expect(toast.error).toHaveBeenCalledWith(
      "mercadoPagoPoint.errors.balanceChanged",
    );
    expect(onPaymentSettled).toHaveBeenCalledTimes(1);
    expect(screen.getByDisplayValue("10.50")).toBeInTheDocument();
  });

  it.each([
    [502, "SERVER_ERROR", "mercadoPagoPoint.toasts.chargeFailed"],
    [
      503,
      "RUNTIME_CONTROL_DISABLED",
      "Changes are switched off on this server. Ask the server administrator to turn them back on.",
    ],
    [409, "CONFLICT", "mercadoPagoPoint.errors.terminalBusy"],
    [
      409,
      "mercadopago_charge_in_progress",
      "mercadoPagoPoint.errors.chargeInProgress",
    ],
    [400, "mercadopago_reconnect_required", "mercadoPagoPoint.errors.reconnect"],
    [
      409,
      "mercadopago_currency_mismatch",
      "mercadoPagoPoint.errors.currencyMismatch",
    ],
    [
      400,
      "mercadopago_permissions_missing",
      "mercadoPagoPoint.errors.permissionsMissing",
    ],
    [403, "mercadopago_rejected", "mercadoPagoPoint.errors.rejected"],
    [
      400,
      "mercadopago_amount_too_small",
      "mercadoPagoPoint.errors.amountTooSmall",
    ],
  ])("translates a %s %s failure", async (status, code, expected) => {
    await failCharge(sanitizedError(status, { error: "English text", code }));
    expect(toast.error).toHaveBeenCalledWith(expected);
  });
});
