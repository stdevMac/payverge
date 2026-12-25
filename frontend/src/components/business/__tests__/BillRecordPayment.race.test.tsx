/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";

const mockMarkPayment = jest.fn();
const mockGetCurrent = jest.fn();
let mockPending: unknown[] = [];

jest.mock("@/hooks/useSSEEvents", () => ({ useSSEEvents: jest.fn() }));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => ({
    pendingPayments: mockPending,
    loading: false,
    markPayment: mockMarkPayment,
    rejectPayment: jest.fn(),
    refresh: jest.fn(),
  }),
}));
jest.mock("@/api/cashRegister", () => ({
  __esModule: true,
  cashRegisterApi: {
    getCurrent: (...args: unknown[]) => mockGetCurrent(...args),
  },
}));
jest.mock("@/components/business/payments/MercadoPagoPointCharge", () => ({
  MercadoPagoPointCharge: () => null,
}));
jest.mock("@/components/business/payments/MercadoPagoQRCharge", () => ({
  MercadoPagoQRCharge: () => null,
}));

import { getTranslation } from "@/i18n/getTranslation";
import { BillRecordPayment } from "../BillRecordPayment";

const tString = (key: string) =>
  getTranslation(`billManager.${key}`, "en") as string;

const payment = (remaining: number, status = "open", refresh = jest.fn()) => (
  <BillRecordPayment
    billId={5}
    billNumber="B-5"
    billStatus={status}
    currency="USD"
    remainingAmount={remaining}
    onPaymentRecorded={refresh}
    tString={tString}
    businessId={42}
    canPrint
    onPrintReceipt={jest.fn()}
  />
);
const submit = () => screen.getByRole("button", { name: "Mark as received" });
const cash = () => screen.getByLabelText("Cash received");

async function openForm(refresh = jest.fn()) {
  const view = render(payment(80, "open", refresh));
  fireEvent.click(screen.getByRole("button", { name: "Record payment" }));
  await waitFor(() => expect(submit()).toBeEnabled());
  return view;
}

beforeEach(() => {
  jest.clearAllMocks();
  mockGetCurrent.mockResolvedValue({ session: { status: "open" } });
});

it.each([
  ["paid", "This bill has just been paid"],
  // Its last dish was removed, or a manager voided it: nobody paid.
  ["open", "Nothing is left to pay on this bill"],
  ["voided", "Nothing is left to pay on this bill"],
])(
  "says why nothing is left instead of showing change (bill %s)",
  async (status, title) => {
    const { rerender } = await openForm();
    fireEvent.change(cash(), { target: { value: "100" } });
    expect(screen.getByTestId("record-payment-change")).toHaveTextContent("$20.00");
    rerender(payment(0, status));
    expect(
      await screen.findByText(title),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("record-payment-change")).toBeNull();
    expect(screen.queryByRole("button", { name: "Mark as received" })).toBeNull();
  },
);

it("keeps the change while the own payment is under way", async () => {
  let answer: (value: unknown) => void = () => {};
  mockMarkPayment.mockReturnValue(new Promise((resolve) => (answer = resolve)));
  const { rerender } = await openForm();
  fireEvent.change(cash(), { target: { value: "100" } });
  fireEvent.click(submit());
  rerender(payment(0)); // the live event is faster than the answer
  expect(screen.queryByTestId("record-payment-paid-by-others")).toBeNull();
  expect(screen.getByTestId("record-payment-change")).toHaveTextContent("$20.00");
  answer({ success: true });
  expect(
    await screen.findByTestId("record-payment-settled-change"),
  ).toHaveTextContent("$20.00");
});

it("lets an untouched amount follow the balance, and keeps a typed one", async () => {
  const { rerender } = await openForm();
  expect(cash()).toHaveValue("80.00");
  rerender(payment(50));
  await waitFor(() => expect(cash()).toHaveValue("50.00"));
  expect(screen.getByTestId("record-payment-change")).toBeEmptyDOMElement();
  fireEvent.change(cash(), { target: { value: "45" } });
  rerender(payment(40));
  expect(cash()).toHaveValue("45");
});

it.each([
  ["no answer", undefined],
  ["a server error", { response: { status: 502, data: {} } }],
])(
  "never says that nothing was recorded after %s, and repeats the same payment",
  async (_name, error) => {
    mockMarkPayment.mockResolvedValueOnce({ success: false, message: "", error });
    const { rerender } = await openForm();
    fireEvent.change(cash(), { target: { value: "100" } });
    fireEvent.click(submit());
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        expect.stringContaining("No answer from the server"),
      ),
    );
    // It was recorded after all: the balance is gone, by this very payment.
    rerender(payment(0, "paid"));
    expect(screen.queryByTestId("record-payment-paid-by-others")).toBeNull();
    expect(screen.getByTestId("record-payment-change")).toHaveTextContent("$20.00");
    mockMarkPayment.mockResolvedValueOnce({ success: true });
    await waitFor(() => expect(submit()).toBeEnabled());
    fireEvent.click(submit());
    expect(
      await screen.findByTestId("record-payment-settled-change"),
    ).toHaveTextContent("$20.00");
    expect(mockMarkPayment.mock.calls[1]).toEqual(mockMarkPayment.mock.calls[0]);
  },
);

it("gets the new balance after a refusal and says what happened", async () => {
  mockMarkPayment.mockResolvedValue({
    success: false,
    message: "",
    error: { response: { status: 409, data: { code: "CONFLICT" } } },
  });
  const refresh = jest.fn();
  await openForm(refresh);
  fireEvent.click(submit());
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith(
      "The bill changed in the meantime. Check the amount and try again.",
    ),
  );
  expect(refresh).toHaveBeenCalled();
});
