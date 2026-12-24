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

const charge = (queryClient: QueryClient, remainingAmount: number) => (
  <QueryClientProvider client={queryClient}>
    <MercadoPagoPointCharge
      businessId={1}
      billId={42}
      remainingAmount={remainingAmount}
      currency="ARS"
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
    mockCharge.mockReset().mockResolvedValue({ order_id: "ORD_1" });
    mockOrderStatus
      .mockReset()
      .mockResolvedValue({ order_id: "ORD_1", status: "pending" });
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
