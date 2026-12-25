/**
 * @jest-environment jsdom
 */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import toast from "react-hot-toast";
import { MercadoPagoQRCharge } from "./MercadoPagoQRCharge";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/api/currency", () => ({
  formatCurrency: (value: number) => `$${value.toFixed(2)}`,
}));

const mockCharge = jest.fn();
const mockOrderStatus = jest.fn();
const mockCancelOrder = jest.fn();

jest.mock("@/api/plugins", () => ({
  PLUGIN: { mercadopago: "mercadopago" },
  mercadoPagoQRAPI: {
    charge: (...args: unknown[]) => mockCharge(...args),
    // Component polls orderStatus (not getOrder) — mock the real method.
    orderStatus: (...args: unknown[]) => mockOrderStatus(...args),
    cancelOrder: (...args: unknown[]) => mockCancelOrder(...args),
  },
  paymentPluginAPI: {
    getBillPaymentStatus: jest.fn(),
    getBusinessPaymentPlugins: jest.fn().mockResolvedValue({
      plugins: [{ name: "mercadopago", is_active: true }],
    }),
  },
}));

jest.mock("@/constants/plugins", () => ({
  PLUGIN: { mercadopago: "mercadopago" },
}));

function renderQR() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const qr = (remaining: number) => (
    <QueryClientProvider client={client}>
      <MercadoPagoQRCharge
        businessId={1}
        billId={42}
        remainingAmount={remaining}
        currency="ARS"
      />
    </QueryClientProvider>
  );
  const view = render(qr(25));
  return { ...view, setRemaining: (n: number) => view.rerender(qr(n)) };
}

/** The plain Error the axiosInstance interceptor rejects with. */
function sanitizedError(status: number, data: Record<string, unknown>) {
  return Object.assign(new Error(String(data.error ?? "")), {
    status,
    response: { status, data },
  });
}

describe("MercadoPagoQRCharge", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockOrderStatus.mockResolvedValue({
      order_id: "ORD_EXISTING",
      status: "pending",
    });
  });

  // F10 + P6d: 409 with order_id must enter polling via orderStatus API and
  // show other-device copy when no QR image is available yet.
  it("enters polling phase on 409 conflict with order_id and polls orderStatus", async () => {
    const err = sanitizedError(409, { order_id: "ORD_EXISTING", error: "pending" });
    mockCharge.mockRejectedValue(err);

    renderQR();

    const openBtn = await screen.findByTestId("mp-qr-charge-open");
    fireEvent.click(openBtn);

    const confirm = await screen.findByTestId("mp-qr-confirm");
    fireEvent.click(confirm);

    await waitFor(() => {
      expect(screen.getByTestId("mp-qr-status")).toBeInTheDocument();
    });
    expect(screen.getByTestId("mp-qr-cancel-order")).toBeInTheDocument();
    expect(screen.getByText("ORD_EXISTING")).toBeInTheDocument();
    expect(screen.queryByTestId("mp-qr-confirm")).not.toBeInTheDocument();

    await waitFor(() => {
      expect(mockOrderStatus).toHaveBeenCalledWith("1", "ORD_EXISTING");
    });
    expect(screen.getByTestId("mp-qr-other-device")).toBeInTheDocument();
  });

  it.each([
    [502, "SERVER_ERROR", "mercadoPagoQR.toasts.chargeFailed"],
    [
      503,
      "RUNTIME_CONTROL_DISABLED",
      "Changes are switched off on this server. Ask the server administrator to turn them back on.",
    ],
    [
      409,
      "mercadopago_charge_in_progress",
      "mercadoPagoPoint.errors.chargeInProgress",
    ],
    [400, "mercadopago_reconnect_required", "mercadoPagoPoint.errors.reconnect"],
  ])("translates a %s %s failure", async (status, code, expected) => {
    mockCharge.mockRejectedValue(
      sanitizedError(status, { error: "English text", code }),
    );
    renderQR();
    fireEvent.click(await screen.findByTestId("mp-qr-charge-open"));
    fireEvent.click(await screen.findByTestId("mp-qr-confirm"));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expected));
  });

  it("asks what 1.250 means instead of guessing", async () => {
    renderQR();
    fireEvent.click(await screen.findByTestId("mp-qr-charge-open"));
    fireEvent.change(await screen.findByTestId("mp-qr-amount"), {
      target: { value: "1.250" },
    });
    fireEvent.click(screen.getByTestId("mp-qr-confirm"));
    expect(mockCharge).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /did you mean/i }));
    expect(screen.queryByRole("button", { name: /did you mean/i })).toBeNull();
  });

  it("follows the balance, but keeps an amount that staff typed", async () => {
    const { setRemaining } = renderQR();
    fireEvent.click(await screen.findByTestId("mp-qr-charge-open"));
    const amount = await screen.findByTestId("mp-qr-amount");
    expect(amount).toHaveValue("25.00");
    setRemaining(20);
    await waitFor(() => expect(amount).toHaveValue("20.00"));
    fireEvent.change(amount, { target: { value: "8" } });
    setRemaining(15);
    expect(amount).toHaveValue("8");
  });

  it("renders QR image when orderStatus returns qr_png_base64 after 409", async () => {
    const err = sanitizedError(409, { order_id: "ORD_WITH_QR", error: "pending" });
    mockCharge.mockRejectedValue(err);
    mockOrderStatus.mockResolvedValue({
      order_id: "ORD_WITH_QR",
      status: "pending",
      qr_data: "00020126...",
      qr_png_base64: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
    });

    renderQR();
    fireEvent.click(await screen.findByTestId("mp-qr-charge-open"));
    fireEvent.click(await screen.findByTestId("mp-qr-confirm"));

    await waitFor(() => {
      expect(screen.getByTestId("mp-qr-image")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("mp-qr-other-device")).not.toBeInTheDocument();
  });

  describe("when the countdown ends", () => {
    const start = Date.now();
    let now = start;
    beforeEach(() => {
      now = start;
      jest.spyOn(Date, "now").mockImplementation(() => now);
      mockCharge.mockResolvedValue({
        order_id: "ORD_LATE",
        qr_png_base64: "iVBORw0KGgo=",
        // The server's clock is an hour behind this device.
        expires_at: new Date(start - 3_000_000).toISOString(),
        expires_in_seconds: 600,
      });
      mockOrderStatus.mockResolvedValue({ order_id: "ORD_LATE", status: "pending" });
    });
    afterEach(() => jest.restoreAllMocks());

    const tickTo = async (seconds: number) => {
      now = start + seconds * 1000;
      await act(() => new Promise<void>((done) => setTimeout(done, 1100)));
    };

    it("keeps looking for a late payment and then offers a new code", async () => {
      renderQR();
      fireEvent.click(await screen.findByTestId("mp-qr-charge-open"));
      fireEvent.click(await screen.findByTestId("mp-qr-confirm"));
      expect(await screen.findByTestId("mp-qr-image")).toBeInTheDocument();

      await tickTo(601);
      expect(screen.queryByTestId("mp-qr-image")).toBeNull();
      expect(screen.getByText("mercadoPagoQR.status.checking")).toBeInTheDocument();
      expect(screen.queryByTestId("mp-qr-regenerate")).toBeNull();

      await tickTo(640);
      expect(screen.getByTestId("mp-qr-regenerate")).toBeInTheDocument();

      mockOrderStatus.mockResolvedValue({ order_id: "ORD_LATE", status: "completed" });
      await screen.findByText("mercadoPagoQR.status.completed", undefined, {
        timeout: 4000,
      });
    }, 15_000);
  });

  it("opens a fresh form after a finished charge instead of its old result", async () => {
    mockCharge.mockResolvedValue({
      order_id: "ORD_OLD",
      qr_png_base64: "iVBORw0KGgo=",
      expires_at: new Date(Date.now() + 60_000).toISOString(),
    });
    mockOrderStatus.mockResolvedValue({ order_id: "ORD_OLD", status: "failed" });

    renderQR();
    fireEvent.click(await screen.findByTestId("mp-qr-charge-open"));
    fireEvent.click(await screen.findByTestId("mp-qr-confirm"));
    await screen.findByText("mercadoPagoQR.status.failed");

    fireEvent.click(screen.getByTestId("mp-qr-charge-open"));
    expect(await screen.findByTestId("mp-qr-confirm")).toBeInTheDocument();
    expect(screen.queryByText("ORD_OLD")).not.toBeInTheDocument();
  });
});
