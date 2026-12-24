/** @jest-environment jsdom */
import fs from "fs";
import path from "path";

import {
  clearOrderSubmission,
  readOrderSubmission,
  storeOrderSubmission,
} from "./_orderSubmissionKey";

const HOUR = 60 * 60 * 1000;

describe("unconfirmed order key across a reload", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => jest.restoreAllMocks());

  it("gives the same key back for the same cart after a reload", () => {
    storeOrderSubmission("T1", { signature: "cart-a", key: "k1" });
    expect(readOrderSubmission("T1", "cart-a", HOUR)).toEqual({
      signature: "cart-a",
      key: "k1",
    });
  });

  it("does not reuse the key for a changed cart or another table", () => {
    storeOrderSubmission("T1", { signature: "cart-a", key: "k1" });
    expect(readOrderSubmission("T1", "cart-b", HOUR)).toBeNull();
    expect(readOrderSubmission("T2", "cart-a", HOUR)).toBeNull();
  });

  it("forgets the key once the cart itself would have expired", () => {
    const now = Date.now();
    storeOrderSubmission("T1", { signature: "cart-a", key: "k1" });
    jest.spyOn(Date, "now").mockReturnValue(now + HOUR + 5000);
    expect(readOrderSubmission("T1", "cart-a", HOUR)).toBeNull();
  });

  it("forgets the key after the order is confirmed", () => {
    storeOrderSubmission("T1", { signature: "cart-a", key: "k1" });
    clearOrderSubmission("T1");
    expect(readOrderSubmission("T1", "cart-a", HOUR)).toBeNull();
  });

  it.each(["not json", "null", "{}", '{"signature":"cart-a","key":7}'])(
    "ignores a corrupt entry: %s",
    (raw) => {
      localStorage.setItem("payverge_order_submission_T1", raw);
      expect(readOrderSubmission("T1", "cart-a", HOUR)).toBeNull();
    },
  );

  it("never throws when storage is unavailable", () => {
    for (const method of ["getItem", "setItem", "removeItem"] as const) {
      jest.spyOn(Storage.prototype, method).mockImplementation(() => {
        throw new Error("denied");
      });
    }
    expect(() =>
      storeOrderSubmission("T1", { signature: "a", key: "k" }),
    ).not.toThrow();
    expect(readOrderSubmission("T1", "a", HOUR)).toBeNull();
    expect(() => clearOrderSubmission("T1")).not.toThrow();
  });

  it("is what the menu page uses to create, reuse and clear the key", () => {
    const source = fs.readFileSync(path.resolve(__dirname, "page.tsx"), "utf8");
    expect(source).toMatch(
      /readOrderSubmission\([\s\S]{0,120}?\) \?\? \{ signature, key: randomUUID\(\) \};\s*storeOrderSubmission\(tableCode, submission\)/,
    );
    expect(source).toMatch(
      /const clearCart = useCallback\([\s\S]{0,400}?clearOrderSubmission\(tableCode\)/,
    );
    expect(source).toMatch(
      /const clearGuestOrderIdempotencyKey = useCallback\([\s\S]{0,300}?clearOrderSubmission\(tableCode\)/,
    );
  });
});
