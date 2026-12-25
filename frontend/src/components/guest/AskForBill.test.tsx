/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import toast from "react-hot-toast";
import AskForBill from "@/components/guest/AskForBill";
import { createServiceCall, getServiceCallStatus } from "@/api/bills";
import { requestAlternativePayment } from "@/api/alternativePayments";
import { PaymentMethod } from "@/types/alternativePayments";

jest.mock("@/api/bills", () => ({
  createServiceCall: jest.fn(),
  getServiceCallStatus: jest.fn(),
}));
jest.mock("@/api/alternativePayments", () => ({
  requestAlternativePayment: jest.fn(),
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: jest.fn() },
}));
jest.mock("@/i18n/GuestTranslationProvider", () => {
  const translation = {
    t: (key: string, values?: { time?: string }) =>
      values?.time ? `${key} ${values.time}` : key,
    currentLanguage: "es",
  };
  return { useGuestTranslation: () => translation };
});

const call = createServiceCall as jest.Mock;
const status = getServiceCallStatus as jest.Mock;
const pay = requestAlternativePayment as jest.Mock;
const props = {
  tableCode: "T1",
  billToken: "tok",
  amount: 42.5,
  counterReady: true,
  primary: true,
  timezone: "America/Argentina/Buenos_Aires",
};
const show = async (extra: Partial<typeof props> = {}) => {
  const view = render(<AskForBill {...props} {...extra} />);
  await act(async () => {});
  return view;
};
const tap = (name: string) =>
  act(async () => {
    fireEvent.click(screen.getByRole("button", { name }));
  });

beforeEach(() => {
  jest.useFakeTimers();
  // 21:05 in Buenos Aires.
  jest.setSystemTime(new Date("2026-06-14T00:05:00Z"));
  jest.clearAllMocks();
  localStorage.clear();
  status.mockResolvedValue({ status: "none", reason: null });
  call.mockResolvedValue("open");
  pay.mockResolvedValue({ success: true });
});
afterEach(() => jest.useRealTimers());

it("calls the staff, tells them the amount and says when", async () => {
  await show();
  await tap("bill.askForBill");
  expect(call).toHaveBeenCalledWith("T1", "check");
  expect(pay).toHaveBeenCalledWith(
    "tok",
    "42.50",
    PaymentMethod.CASH,
    "bill.cashierGuestLabel",
  );
  expect(screen.getByRole("status")).toHaveTextContent("bill.askedForBillAt 21:05");
  expect(screen.queryByRole("button")).toBeNull();
});

it("only calls the staff where no payment can be taken", async () => {
  await show({ counterReady: false });
  await tap("bill.askForBill");
  expect(call).toHaveBeenCalledTimes(1);
  expect(pay).not.toHaveBeenCalled();
  expect(screen.getByRole("status")).toHaveTextContent("21:05");
});

it("does not reserve the balance while the bill can be paid from the phone", async () => {
  await show({ primary: false });
  await tap("bill.askForBill");
  expect(call).toHaveBeenCalledWith("T1", "check");
  expect(pay).not.toHaveBeenCalled();
  expect(screen.getByRole("status")).toHaveTextContent("21:05");
});

it("can be asked again once a later call took its place", async () => {
  await show();
  await tap("bill.askForBill");
  expect(screen.queryByRole("button")).toBeNull();
  status.mockResolvedValue({ status: "open", reason: "water" });
  await act(async () => {
    await jest.advanceTimersByTimeAsync(16_000);
  });
  expect(screen.getByRole("status")).toHaveTextContent("21:05");
  expect(screen.getByRole("button", { name: "bill.askForBillAgain" })).toBeEnabled();
});

it("still knows the time after a reload, by the server's clock", async () => {
  status.mockResolvedValue({
    status: "acknowledged",
    reason: "check",
    askedAt: "2026-06-13T23:58:00Z",
  });
  await show();
  expect(screen.getByRole("status")).toHaveTextContent("bill.askedForBillAt 20:58");
  expect(screen.getByRole("status")).toHaveTextContent("serviceCall.onTheWay");
});

it("lets the guest ask again once the staff closed the call", async () => {
  const { unmount } = await show();
  await tap("bill.askForBill");
  unmount();
  await show();
  expect(screen.getByRole("status")).toHaveTextContent("21:05");
  expect(screen.getByRole("button", { name: "bill.askForBillAgain" })).toBeEnabled();
});

it("does not carry the answer over to the next bill", async () => {
  const { unmount } = await show();
  await tap("bill.askForBill");
  unmount();
  await show({ billToken: "next" });
  expect(screen.getByRole("status")).toBeEmptyDOMElement();
  expect(screen.getByRole("button", { name: "bill.askForBill" })).toBeEnabled();
});

it("counts as told when only one of the two ways worked", async () => {
  call.mockRejectedValue(new Error("cooling down"));
  await show();
  await tap("bill.askForBill");
  expect(screen.getByRole("status")).toHaveTextContent("21:05");
  expect(toast.error).not.toHaveBeenCalled();
});

it("never claims the staff were told when nothing got through", async () => {
  call.mockRejectedValue(new Error("offline"));
  pay.mockRejectedValue(new Error("offline"));
  await show();
  await tap("bill.askForBill");
  expect(toast.error).toHaveBeenCalledWith("serviceCall.error");
  expect(screen.getByRole("status")).toBeEmptyDOMElement();
  expect(screen.getByRole("button", { name: "bill.askForBill" })).toBeEnabled();
});

it("says so when the staff were at the table a moment ago", async () => {
  const justHere = new Error("cooling down");
  justHere.name = "ServiceCallCooldownError";
  call.mockRejectedValue(justHere);
  await show({ counterReady: false });
  await tap("bill.askForBill");
  expect(toast.error).toHaveBeenCalledWith("serviceCall.cooldown");
  expect(screen.getByRole("status")).toBeEmptyDOMElement();
});

it("asks once on a double tap", async () => {
  await show();
  const button = screen.getByRole("button", { name: "bill.askForBill" });
  await act(async () => {
    fireEvent.click(button);
    fireEvent.click(button);
  });
  expect(call).toHaveBeenCalledTimes(1);
  expect(pay).toHaveBeenCalledTimes(1);
});
