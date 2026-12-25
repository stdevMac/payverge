/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import toast from "react-hot-toast";

const mockMarkPayment = jest.fn();
const mockGetCurrent = jest.fn();
const mockOpenSession = jest.fn();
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
    openSession: (...args: unknown[]) => mockOpenSession(...args),
  },
}));
jest.mock("@/components/business/payments/MercadoPagoPointCharge", () => ({
  MercadoPagoPointCharge: () => null,
}));
jest.mock("@/components/business/payments/MercadoPagoQRCharge", () => ({
  MercadoPagoQRCharge: () => null,
}));

import { getTranslation } from "@/i18n/getTranslation";
import { PaymentMethod } from "@/types/alternativePayments";
import { BillRecordPayment } from "../BillRecordPayment";

const drawerRequired = {
  success: false,
  message: "",
  error: { response: { status: 409, data: { code: "cash_session_required" } } },
};

const tString = (key: string) =>
  getTranslation(`billManager.${key}`, "en") as string;

function renderPayment(
  remaining = 32.5,
  currency = "USD",
  billStatus: React.ComponentProps<typeof BillRecordPayment>["billStatus"] = "open",
  waitingOrders?: number,
  chargedWaitingOrders?: number,
) {
  render(
    <BillRecordPayment
      billId={5}
      billNumber="B-5"
      billStatus={billStatus}
      waitingOrders={waitingOrders}
      chargedWaitingOrders={chargedWaitingOrders}
      currency={currency}
      remainingAmount={remaining}
      onPaymentRecorded={jest.fn()}
      tString={tString}
      businessId={42}
      canPrint
      onPrintReceipt={jest.fn()}
    />,
  );
}

const submit = () => screen.getByRole("button", { name: "Mark as received" });

async function openForm() {
  fireEvent.click(screen.getByRole("button", { name: "Record payment" }));
  await waitFor(() => expect(submit()).toBeEnabled());
}

const typeCash = (value: string) =>
  fireEvent.change(screen.getByLabelText("Cash received"), {
    target: { value },
  });

beforeEach(() => {
  jest.clearAllMocks();
  mockPending = [];
  mockMarkPayment.mockResolvedValue({ success: true });
  mockGetCurrent.mockResolvedValue({ session: { status: "open" } });
  mockOpenSession.mockResolvedValue({ id: 9, status: "open" });
});

it("shows the change with and without the tip, and sends the same amounts", async () => {
  renderPayment(80);
  await openForm();
  typeCash("100");
  expect(
    screen.queryByTestId("record-payment-change-after-tip"),
  ).not.toBeInTheDocument();
  const tip = screen.getByLabelText("Tip (optional)");
  fireEvent.change(tip, { target: { value: "30" } });
  expect(
    screen.getByTestId("record-payment-change-after-tip"),
  ).toHaveTextContent("If the tip comes out of it: $0.00");
  fireEvent.change(tip, { target: { value: "5" } });
  expect(screen.getByTestId("record-payment-change")).toHaveTextContent(
    "Change: $20.00If the tip comes out of it: $15.00",
  );
  fireEvent.click(submit());
  expect(
    await screen.findByTestId("record-payment-settled-change"),
  ).toHaveTextContent("If the tip comes out of it: $15.00");
  expect(mockMarkPayment).toHaveBeenCalledWith(
    undefined,
    "80.00",
    PaymentMethod.CASH,
    undefined,
    expect.objectContaining({ tipAmount: "5.00" }),
  );
});

it("warns that orders wait for approval and are not on the bill", async () => {
  renderPayment(40, "USD", "open", 2);
  expect(screen.getByTestId("record-payment-waiting-orders")).toHaveTextContent(
    /^2 orders are waiting for approval and are not on this bill yet/,
  );
  await openForm();
  expect(screen.getAllByTestId("record-payment-waiting-orders")).toHaveLength(2);
});

it("says that an order the bill already charges has not reached the kitchen", () => {
  renderPayment(40, "USD", "open", 0, 1);
  expect(
    screen.getByTestId("record-payment-waiting-orders"),
  ).toHaveTextContent(
    /^1 order on this bill is still waiting for approval, so the kitchen does not have it yet\.$/,
  );
});

it("does not talk about waiting orders on a paid bill or without any", () => {
  renderPayment(40);
  renderPayment(0, "USD", "paid", 1);
  expect(
    screen.queryByTestId("record-payment-waiting-orders"),
  ).not.toBeInTheDocument();
});

it.each([
  [32.5, "USD", "50", "32.50", /Change: \$17\.50/],
  [18300, "ARS", "20000", "18300.00", /Change: .*1,700/],
  [3250, "JPY", "5000", "3250.00", /Change: .*1,750(?!\.)/],
])(
  "takes more than the %s %s balance, records only the balance and shows the change",
  async (remaining, currency, typed, recorded, change) => {
    renderPayment(remaining, currency);
    await openForm();
    typeCash(typed);
    expect(screen.getByTestId("record-payment-change")).toHaveTextContent(change);
    fireEvent.click(submit());

    expect(
      await screen.findByTestId("record-payment-settled-change"),
    ).toHaveTextContent(change);
    expect(mockMarkPayment).toHaveBeenCalledTimes(1);
    expect(mockMarkPayment).toHaveBeenCalledWith(
      undefined,
      recorded,
      PaymentMethod.CASH,
      undefined,
      expect.objectContaining({ tipAmount: undefined }),
    );
    // A toast would cover Print receipt and Done.
    expect(toast.success).not.toHaveBeenCalled();
  },
);

it("fills a quick amount and keeps the tip out of the change", async () => {
  renderPayment();
  await openForm();
  fireEvent.click(screen.getByRole("button", { name: "$50.00" }));
  fireEvent.change(screen.getByLabelText("Tip (optional)"), {
    target: { value: "5" },
  });
  expect(screen.getByTestId("record-payment-change")).toHaveTextContent(
    "Change: $17.50",
  );
  fireEvent.click(submit());
  await waitFor(() =>
    expect(mockMarkPayment).toHaveBeenCalledWith(
      undefined,
      "32.50",
      PaymentMethod.CASH,
      undefined,
      expect.objectContaining({ tipAmount: "5.00" }),
    ),
  );
});

it("still refuses a card payment above the balance", async () => {
  renderPayment();
  await openForm();
  typeCash("50");
  await userEvent.click(screen.getByRole("button", { name: /Payment method/ }));
  await userEvent.click(await screen.findByRole("option", { name: "Card" }));
  expect(
    await screen.findByText("Amount exceeds the remaining balance."),
  ).toBeInTheDocument();
  expect(screen.queryByTestId("record-payment-change")).toBeNull();
  fireEvent.click(submit());
  expect(mockMarkPayment).not.toHaveBeenCalled();
});

it("submits with Enter", async () => {
  renderPayment();
  await openForm();
  // Enter reaches the form through its submit button in the footer.
  expect((submit() as HTMLButtonElement).form).toBe(
    screen.getByLabelText<HTMLInputElement>("Cash received").form,
  );
  fireEvent.submit((submit() as HTMLButtonElement).form!);
  await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(1));
});

it("asks for the cash in the drawer, and Enter there does not take the payment", async () => {
  mockGetCurrent.mockResolvedValue({
    session: null,
    suggested_opening_float: 200,
  });
  renderPayment();
  fireEvent.click(screen.getByRole("button", { name: "Record payment" }));
  const float = await screen.findByLabelText("Cash in the drawer now");
  expect(float).toHaveValue("200.00");
  await userEvent.clear(float);
  await userEvent.type(float, "150{Enter}");
  await waitFor(() =>
    expect(mockOpenSession).toHaveBeenCalledWith(
      "42",
      expect.objectContaining({ opening_float: 150 }),
    ),
  );
  await waitFor(() => expect(submit()).toBeEnabled());
  expect(mockMarkPayment).not.toHaveBeenCalled();
});

it("accepts a drawer that a colleague opened meanwhile", async () => {
  mockGetCurrent.mockResolvedValueOnce({ session: null });
  mockOpenSession.mockRejectedValue(new Error("409"));
  renderPayment();
  fireEvent.click(screen.getByRole("button", { name: "Record payment" }));
  fireEvent.click(await screen.findByTestId("cash-session-open-drawer"));
  await waitFor(() => expect(submit()).toBeEnabled());
  expect(toast.error).not.toHaveBeenCalled();
});

it("offers the drawer when it was closed while the form was open", async () => {
  mockGetCurrent
    .mockResolvedValueOnce({ session: { status: "open" } })
    .mockResolvedValue({ session: null });
  mockMarkPayment.mockResolvedValueOnce(drawerRequired);
  renderPayment();
  await openForm();
  fireEvent.click(submit());
  expect(
    await screen.findByTestId("cash-session-open-drawer"),
  ).toBeInTheDocument();
});

it("gives a failed drawer check a retry", async () => {
  mockGetCurrent.mockRejectedValueOnce(new Error("network"));
  renderPayment();
  fireEvent.click(screen.getByRole("button", { name: "Record payment" }));
  await screen.findByTestId("cash-session-error");
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  await waitFor(() => expect(submit()).toBeEnabled());
});

describe("a guest's cash request with the drawer closed", () => {
  beforeEach(() => {
    mockPending = [
      {
        id: "17",
        billId: "5",
        participantName: "Jane",
        participantAddress: "guest",
        amount: "32500000",
        paymentMethod: PaymentMethod.CASH,
        timestamp: Date.now(),
        status: "pending",
      },
    ];
    mockGetCurrent.mockResolvedValue({
      session: null,
      suggested_opening_float: 80,
    });
  });

  const confirm = () =>
    fireEvent.click(screen.getByRole("button", { name: "Confirm received" }));

  it("opens the drawer in place and retries the confirmation once", async () => {
    mockMarkPayment
      .mockResolvedValueOnce(drawerRequired)
      .mockResolvedValueOnce({ success: true });
    renderPayment();
    confirm();
    expect(await screen.findByLabelText("Cash in the drawer now")).toHaveValue(
      "80.00",
    );
    expect(toast.error).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("cash-session-open-drawer"));

    await waitFor(() => expect(mockMarkPayment).toHaveBeenCalledTimes(2));
    expect(mockMarkPayment.mock.calls[1]).toEqual(mockMarkPayment.mock.calls[0]);
    await waitFor(() => expect(toast.success).toHaveBeenCalled());
    expect(screen.queryByTestId("cash-session-open-drawer")).toBeNull();
  });

  it("does not loop when the retry is refused too", async () => {
    mockMarkPayment.mockResolvedValue(drawerRequired);
    renderPayment();
    confirm();
    fireEvent.click(await screen.findByTestId("cash-session-open-drawer"));
    await waitFor(() => expect(toast.error).toHaveBeenCalledTimes(1));
    expect(mockMarkPayment).toHaveBeenCalledTimes(2);
  });
});

it("says what is left when the amount is below the balance", async () => {
  renderPayment();
  await openForm();
  expect(screen.getByTestId("record-payment-change")).toBeEmptyDOMElement();
  typeCash("20");
  expect(screen.getByTestId("record-payment-change")).toHaveTextContent(
    "Still to pay: $12.50",
  );
});

it("offers the amount meant by a thousands separator, as cash and as tip", async () => {
  renderPayment(18300, "ARS");
  await openForm();
  typeCash("20.000");
  fireEvent.click(submit());
  expect(mockMarkPayment).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: /Did you mean/ }));
  expect(screen.getByTestId("record-payment-change")).toHaveTextContent(
    /Change: .*1,700/,
  );
  fireEvent.change(screen.getByLabelText("Tip (optional)"), {
    target: { value: "1.500" },
  });
  await userEvent.click(screen.getByRole("button", { name: /Did you mean/ }));
  fireEvent.click(submit());
  await waitFor(() =>
    expect(mockMarkPayment).toHaveBeenCalledWith(
      undefined,
      "18300.00",
      PaymentMethod.CASH,
      undefined,
      expect.objectContaining({ tipAmount: "1500.00" }),
    ),
  );
});

it("asks before a typed amount is dropped, but not for an untouched form", async () => {
  renderPayment();
  await openForm();
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Mark as received" })).toBeNull(),
  );

  await openForm();
  typeCash("20");
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(await screen.findByText("Leave without recording?")).toBeInTheDocument();
  expect(screen.getByLabelText("Cash received")).toHaveValue("20");
});

it("brings the drawer question into view after Confirm received", async () => {
  const scroll = jest.fn();
  Element.prototype.scrollIntoView = scroll;
  mockPending = [
    {
      id: "17",
      billId: "5",
      participantName: "Jane",
      participantAddress: "guest",
      amount: "32500000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: Date.now(),
      status: "pending",
    },
  ];
  mockGetCurrent.mockResolvedValue({ session: null });
  mockMarkPayment.mockResolvedValue(drawerRequired);
  renderPayment();
  fireEvent.click(screen.getByRole("button", { name: "Confirm received" }));
  const float = await screen.findByLabelText("Cash in the drawer now");
  await waitFor(() => expect(float).toHaveFocus());
  expect(scroll).toHaveBeenCalled();

  // The question is already open: pressing again goes back to it.
  const again = screen.getByRole("button", { name: "Confirm received" });
  await waitFor(() => expect(again).toBeEnabled());
  again.focus();
  scroll.mockClear();
  fireEvent.click(again);
  await waitFor(() =>
    expect(screen.getByLabelText("Cash in the drawer now")).toHaveFocus(),
  );
  expect(scroll).toHaveBeenCalled();

  fireEvent.change(float, { target: { value: "1.500" } });
  expect(screen.getByRole("button", { name: /Did you mean/ })).toBeVisible();
  expect(
    screen.getByText(/without a thousands separator, for example 1500\.$/),
  ).toBeInTheDocument();
});

it("offers no Confirm received for a request left on a closed bill", () => {
  mockPending = [
    {
      id: "17",
      billId: "5",
      participantName: "Jane",
      participantAddress: "guest",
      amount: "32500000",
      paymentMethod: PaymentMethod.CASH,
      timestamp: Date.now(),
      status: "pending",
    },
  ];
  renderPayment(0, "USD", "closed");
  expect(screen.getByText("Jane")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Confirm received" })).toBeNull();
  expect(screen.queryByText("Awaiting staff")).toBeNull();
});
