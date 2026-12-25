import { quickCashAmounts, splitCashTender } from "./cashTender";

describe("splitCashTender", () => {
  it.each([
    [50, 32.5, { applied: 32.5, change: 17.5 }],
    [32.5, 32.5, { applied: 32.5, change: 0 }],
    [20, 32.5, { applied: 20, change: 0 }],
    [20000, 18300, { applied: 18300, change: 1700 }],
    [5000, 3250, { applied: 3250, change: 1750 }],
    // Cents that floating point gets wrong.
    [20, 17.9, { applied: 17.9, change: 2.1 }],
  ])("%s received on %s", (received, remaining, expected) => {
    expect(splitCashTender(received, remaining)).toEqual(expected);
  });
});

describe("quickCashAmounts", () => {
  it.each([
    [32.5, "USD", [35, 40, 50, 100]],
    [8.75, "USD", [9, 10, 20]],
    [18300, "ARS", [20000, 50000, 100000]],
    [3250, "JPY", [3500, 4000, 5000, 10000]],
  ])("suggests round notes above %s %s", (remaining, currency, expected) => {
    expect(quickCashAmounts(remaining, currency)).toEqual(expected);
  });

  it("offers only whole units in yen and nothing on a paid bill", () => {
    for (const amount of quickCashAmounts(7, "JPY")) {
      expect(Number.isInteger(amount)).toBe(true);
    }
    expect(quickCashAmounts(0, "USD")).toEqual([]);
  });
});
