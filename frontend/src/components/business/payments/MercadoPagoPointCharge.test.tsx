/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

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

describe("MercadoPagoPointCharge", () => {
  beforeEach(() => {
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
});
