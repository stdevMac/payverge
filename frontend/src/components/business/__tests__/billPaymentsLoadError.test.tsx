/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

const mockRefresh = jest.fn();
const mockHook = {
  current: {} as Record<string, unknown>,
};

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useAlternativePayments", () => ({
  useBusinessAlternativePayments: () => mockHook.current,
}));

import AlternativePaymentManager from "../AlternativePaymentManager";
import { BillRecordPayment } from "../BillRecordPayment";

beforeEach(() => {
  mockRefresh.mockClear();
  mockHook.current = {
    paymentBreakdown: null,
    pendingPayments: [],
    loading: false,
    isRefreshing: false,
    error: "Failed to load payment data",
    refresh: mockRefresh,
    markPayment: jest.fn(),
    rejectPayment: jest.fn(),
  };
});

const recordPayment = (
  <BillRecordPayment
    billId={5}
    billNumber="B-5"
    billStatus="open"
    currency="USD"
    remainingAmount={20}
    onPaymentRecorded={jest.fn()}
    tString={(key: string) => key}
  />
);

it("says that guest payment requests could not be loaded, with a retry", () => {
  render(recordPayment);
  expect(screen.getByRole("alert")).toHaveTextContent(
    "recordPayment.loadError.title",
  );
  fireEvent.click(
    screen.getByRole("button", { name: "recordPayment.loadError.retry" }),
  );
  expect(mockRefresh).toHaveBeenCalledTimes(1);
});

it("keeps quiet when only a background refresh failed", () => {
  mockHook.current.paymentBreakdown = { remaining: "20000000" };
  render(recordPayment);
  expect(screen.queryByRole("alert")).toBeNull();
});

it("does not offer to record a payment when the paid amounts are unknown", () => {
  render(
    <AlternativePaymentManager billId="5" billTotal={20} currency="USD" />,
  );
  expect(screen.getByRole("alert")).toHaveTextContent("loadError.title");
  const buttons = screen.getAllByRole("button");
  expect(buttons).toHaveLength(1);
  fireEvent.click(buttons[0]);
  expect(mockRefresh).toHaveBeenCalledTimes(1);
});
