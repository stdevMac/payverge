/** @jest-environment jsdom */
import fs from "fs";
import path from "path";

import {
  buildCartSignature,
  type GuestOrderItemPayload,
} from "./_orderSubmission";
import {
  abandonOrderSubmission,
  clearOrderSubmission,
  forgetOrderKeys,
  nextOrderSubmission,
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

  // 1.2.0 kept the prices in the signature. The order was sent, the server was
  // upgraded, the answer was lost, and the guest presses again on the new page.
  it("gives the key of a page from before the upgrade back for the same cart", () => {
    const items = [
      {
        menu_item_name: "Steak",
        quantity: 1,
        price: 20,
        item_type: "menu_item" as const,
        options: [{ id: "o1", name: "Fries", price_change: 2 }],
        special_requests: "",
      },
    ] as unknown as GuestOrderItemPayload[];
    storeOrderSubmission("T1", {
      signature: JSON.stringify({ tableCode: "T1", items }),
      key: "k1",
    });
    expect(
      readOrderSubmission("T1", buildCartSignature("T1", items), HOUR)?.key,
    ).toBe("k1");
    expect(
      readOrderSubmission(
        "T1",
        buildCartSignature("T1", [{ ...items[0], quantity: 2 }]),
        HOUR,
      ),
    ).toBeNull();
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

  describe("keys of orders without an answer", () => {
    let made = 0;
    const next = (
      signature: string,
      current: Parameters<typeof nextOrderSubmission>[2] = null,
    ) =>
      nextOrderSubmission("T1", signature, current, HOUR, () => `new${++made}`);
    beforeEach(() => {
      made = 0;
    });

    it("sends the key of the first cart along with a changed one", () => {
      const first = next("cart-a");
      expect(first).toEqual({ signature: "cart-a", key: "new1", earlier: [] });
      expect(next("cart-b", first).earlier).toEqual(["new1"]);
      // Neither was answered.
      expect(next("cart-c")).toEqual({
        signature: "cart-c",
        key: "new3",
        earlier: ["new1", "new2"],
      });
      // The same cart again is a retry.
      expect(next("cart-c").key).toBe("new3");
    });

    it("keeps the keys when the guest empties the cart, but does not reuse them", () => {
      const left = abandonOrderSubmission("T1", next("cart-a"), HOUR);
      expect(next("cart-a", left)).toEqual({
        signature: "cart-a",
        key: "new2",
        earlier: ["new1"],
      });
      clearOrderSubmission("T1");
      expect(abandonOrderSubmission("T1", null, HOUR)).toBeNull();
    });

    it("keeps the keys of another tab and works without storage", () => {
      const here = next("cart-a");
      storeOrderSubmission("T1", { signature: "x", key: "tab", earlier: ["old"] });
      expect(next("cart-b", here).earlier).toEqual(["old", "tab", "new1"]);
      jest.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
        throw new Error("denied");
      });
      expect(next("cart-c", here).earlier).toEqual(["new1"]);
    });

    it("forgets only what the server answered", () => {
      const first = next("cart-a");
      const second = next("cart-b", first);
      expect(forgetOrderKeys("T1", second, ["new1"])).toEqual({
        signature: "cart-b",
        key: "new2",
        earlier: [],
      });
      expect(next("cart-b").earlier).toEqual([]);
      expect(forgetOrderKeys("T1", first, ["new1"])).toBeNull();
      expect(readOrderSubmission("T1", "cart-b", HOUR)).toBeNull();
    });
  });
});
