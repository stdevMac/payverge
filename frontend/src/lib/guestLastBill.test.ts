/** @jest-environment jsdom */
import {
  LAST_BILL_TTL_MS,
  lastGuestBillToken,
  readAskedForBill,
  readHandledOrders,
  rememberGuestBill,
  storeAskedForBill,
  storeHandledOrders,
} from "./guestLastBill";

beforeEach(() => localStorage.clear());

it("finds the last bill of this table for a few hours only", () => {
  rememberGuestBill("T1", "tok", 1_000);
  expect(lastGuestBillToken("t1", 2_000)).toBe("tok");
  expect(lastGuestBillToken("T2", 2_000)).toBeNull();
  expect(lastGuestBillToken("T1", 1_001 + LAST_BILL_TTL_MS)).toBeNull();
});

it("lets the next bill take its place", () => {
  rememberGuestBill("T1", "old", 1_000);
  rememberGuestBill("T1", "new", 2_000);
  expect(lastGuestBillToken("T1", 3_000)).toBe("new");
});

it("keeps notes per bill and survives broken storage", () => {
  storeHandledOrders("tok", ["1:cancelled"]);
  storeAskedForBill("tok", "2026-06-13T12:00:00Z");
  expect(readHandledOrders("tok")).toEqual(["1:cancelled"]);
  expect(readHandledOrders("next")).toEqual([]);
  expect(readAskedForBill("tok")).toBe("2026-06-13T12:00:00Z");
  expect(readAskedForBill("next")).toBeNull();

  localStorage.setItem("payverge.guest.lastBill", "{broken");
  expect(lastGuestBillToken("T1")).toBeNull();
});
