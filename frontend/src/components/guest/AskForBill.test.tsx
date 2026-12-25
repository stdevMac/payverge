/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import toast from "react-hot-toast";
import AskForBill from "@/components/guest/AskForBill";
import { createServiceCall, getServiceCallStatus } from "@/api/bills";
import { requestAlternativePayment } from "@/api/alternativePayments";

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
  primary: true,
  timezone: "America/Argentina/Buenos_Aires",
};
const show = async (
  extra: Partial<React.ComponentProps<typeof AskForBill>> = {},
) => {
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
});
afterEach(() => jest.useRealTimers());

it.each([true, false])(
  "calls the staff and says when, without reserving the balance (primary: %s)",
  async (primary) => {
    await show({ primary });
    await tap("bill.askForBill");
    expect(call).toHaveBeenCalledTimes(1);
    expect(call).toHaveBeenCalledWith("T1", "check");
    // A payment request would refuse the next coffee, a split and a card.
    expect(pay).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent(
      "bill.askedForBillAt 21:05",
    );
    expect(screen.queryByRole("button")).toBeNull();
  },
);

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

it("never claims the staff were told when nothing got through", async () => {
  call.mockRejectedValue(new Error("offline"));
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
  await show();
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
});

it("does not take a call of the guests who sat here before for its own", async () => {
  status.mockResolvedValue({
    status: "open",
    reason: "check",
    askedAt: "2026-06-13T23:30:00Z",
  });
  const { unmount } = await show({ billOpenedAt: "2026-06-13T23:50:00Z" });
  expect(screen.getByRole("status")).toBeEmptyDOMElement();
  expect(screen.getByRole("button", { name: "bill.askForBill" })).toBeEnabled();
  unmount();

  await show({ billOpenedAt: "2026-06-13T22:00:00Z" });
  expect(screen.getByRole("status")).toHaveTextContent("20:30");
});
