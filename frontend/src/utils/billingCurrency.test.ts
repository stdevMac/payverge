import { billingCurrency } from "./billingCurrency";

describe("billingCurrency", () => {
  it("is the currency amounts are stored in", () => {
    expect(
      billingCurrency({ default_currency: "EUR", display_currency: "USD" }),
    ).toBe("EUR");
  });

  it("falls back to the display currency, not to dollars", () => {
    expect(
      billingCurrency({ default_currency: "", display_currency: "ARS" }),
    ).toBe("ARS");
  });

  it("stays open while nothing is known", () => {
    expect(billingCurrency(null)).toBeUndefined();
    expect(billingCurrency({})).toBeUndefined();
  });
});
