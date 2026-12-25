/** @jest-environment jsdom */
import { act, renderHook } from "@testing-library/react";
import type { Order } from "@/api/orders";

let mockStaff: Record<string, unknown> = {};
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
const mockGetBill = jest.fn();
jest.mock("@/api/bills", () => ({
  getBill: (...args: unknown[]) => mockGetBill(...args),
}));

import { useOrderCancelGate } from "./useOrderCancelGate";

const order = (status: string, paid: number) =>
  ({ id: 3, bill_id: 7, status, bill: { paid_amount: paid } }) as unknown as Order;
const gate = () => renderHook(() => useOrderCancelGate()).result;
const waiter = { isStaff: true, permissions: ["orders:write", "bills:payment"] };
const cook = { isStaff: true, permissions: ["orders:status", "orders:kitchen"] };

beforeEach(() => mockGetBill.mockReset());

it.each([
  ["an owner", { isStaff: false, permissions: [] }, "in_kitchen", 10, false],
  ["a manager", { isStaff: true, isManager: true, permissions: [] }, "ready", 10, false],
  ["a cook on an unpaid bill", cook, "in_kitchen", 0, false],
  ["a cook on a paid bill", cook, "in_kitchen", 10, true],
  ["a waiter once it cooks", waiter, "approved", 0, true],
  ["a waiter while it waits", waiter, "pending", 0, false],
])("%s: %#", (_who, staff, status, paid, asks) => {
  mockStaff = staff;
  expect(gate().current.needsManager(order(status, paid))).toBe(asks);
});

it("uses the paid amount the screen knows better", () => {
  mockStaff = cook;
  expect(gate().current.needsManager(order("in_kitchen", 0), 5)).toBe(true);
});

it.each([
  ["already charged to the paid bill", [{ order_id: 3 }], false],
  ["a line of an unknown order", [{}], false],
  ["not on the bill yet", [{ order_id: 9 }], true],
])("a waiting order that is %s", async (_case, items, may) => {
  mockStaff = waiter;
  mockGetBill.mockResolvedValue({ bill: { paid_amount: 10 }, items });
  const result = gate();
  let answer: boolean | undefined;
  await act(async () => {
    answer = await result.current.mayCancel(order("pending", 10));
  });
  expect(answer).toBe(may);
  // From then on the button itself makes way for the hint.
  expect(result.current.needsManager(order("pending", 10))).toBe(!may);
});

it("leaves it to the server when the bill cannot be read, and reads none unpaid", async () => {
  mockStaff = waiter;
  mockGetBill.mockRejectedValue(new Error("offline"));
  await expect(gate().current.mayCancel(order("pending", 10))).resolves.toBe(true);
  mockGetBill.mockClear();
  await expect(gate().current.mayCancel(order("pending", 0))).resolves.toBe(true);
  expect(mockGetBill).not.toHaveBeenCalled();
});
