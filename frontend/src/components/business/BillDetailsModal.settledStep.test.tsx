/** @jest-environment jsdom */
/**
 * Paying a bill in full makes it "paid", which used to unmount the payment
 * section together with its receipt / close step.
 */
import React from "react";
import { act, render, screen } from "@testing-library/react";

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => ({ degraded: false, blocked: false, reconnect: jest.fn() }),
}));
jest.mock("@/api/splitting", () => ({
  SplittingAPI: { getSplitState: jest.fn(() => new Promise(() => {})) },
}));
jest.mock("./BillVoidRefundActions", () => ({
  BillVoidRefundActions: () => null,
}));
let mockSettled: (open: boolean) => void = () => {};
jest.mock("./BillRecordPayment", () => ({
  BillRecordPayment: ({
    onSettledStepChange,
  }: {
    onSettledStepChange: (open: boolean) => void;
  }) => {
    mockSettled = onSettledStepChange;
    return <div data-testid="record-payment" />;
  },
}));

import { BillDetailsModal } from "./BillDetailsModal";

const modal = (status: string) => (
  <BillDetailsModal
    isOpen
    onClose={jest.fn()}
    bill={
      {
        bill: {
          id: 99,
          bill_number: "B-1",
          status,
          total_amount: 20,
          paid_amount: status === "paid" ? 20 : 0,
          business_id: 42,
          items: "[]",
          created_at: new Date().toISOString(),
        },
        items: [],
        history: [],
      } as unknown as React.ComponentProps<typeof BillDetailsModal>["bill"]
    }
    onCloseBill={jest.fn()}
    onBillUpdated={jest.fn()}
    businessId={42}
    tString={(key) => key}
  />
);

it("keeps the payment section until the settled step is dismissed", () => {
  const view = render(modal("open"));
  act(() => mockSettled(true));
  view.rerender(modal("paid"));
  expect(screen.getByTestId("record-payment")).toBeInTheDocument();
  act(() => mockSettled(false));
  expect(screen.queryByTestId("record-payment")).toBeNull();
});

it("keeps how a closed bill was paid", () => {
  const paid = modal("paid");
  const bill = paid.props.bill!;
  const withPayment = React.cloneElement(paid, {
    bill: {
      ...bill,
      bill: {
        ...bill.bill,
        alternative_payments: [{ id: 1, status: "confirmed", amount: 20 }],
      },
    } as unknown as typeof bill,
  });
  render(withPayment);
  expect(screen.getByTestId("record-payment")).toBeInTheDocument();
});
