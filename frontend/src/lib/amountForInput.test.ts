import { formatCurrency } from "@/api/currency";
import { amountForInput, numberForInput } from "./amountForInput";
import { tryParseLocaleDecimal } from "./parseLocaleDecimal";

const plain = (text: string) => text.replace(/[\u00a0\u202f]/g, " ");

describe("amounts in Spanish follow the country of the currency", () => {
  it.each([
    // currency, language, shown, in a field
    ["MXN", "es", "$1,250.50", "1250.50"],
    ["ARS", "es", "$ 1.250,50", "1250,50"],
    ["ARS", "es-AR", "$ 1.250,50", "1250,50"],
    ["EUR", "es", "1250,50 €", "1250,50"],
    ["USD", "es", "1250,50 US$", "1250,50"],
    ["USD", "en", "$1,250.50", "1250.50"],
    ["MXN", "en", "MX$1,250.50", "1250.50"],
  ])("%s in %s", (currency, locale, shown, field) => {
    const tag = locale === "en" ? "en-US" : locale;
    expect(plain(formatCurrency(1250.5, currency, undefined, tag))).toBe(shown);
    expect(amountForInput(1250.5, currency, locale)).toBe(field);
    // What is shown and what a field holds both read back as the same amount.
    expect(tryParseLocaleDecimal(field, { currency })).toBe(1250.5);
    if (currency !== "USD" && !shown.includes("MX")) {
      expect(tryParseLocaleDecimal(shown, { currency })).toBe(1250.5);
    }
  });

  it.each(["MXN", "ARS", "EUR", "USD"])(
    "never takes %s with one sign and three digits for a guess",
    (currency) => {
      expect(tryParseLocaleDecimal("1.250", { currency })).toBeNull();
      expect(tryParseLocaleDecimal("1,250", { currency })).toBeNull();
      expect(tryParseLocaleDecimal("1,250.50", { currency })).toBe(1250.5);
      expect(tryParseLocaleDecimal("1.250,50", { currency })).toBe(1250.5);
    },
  );

  it("writes no decimals for a currency that has none", () => {
    expect(amountForInput(12500, "CLP", "es")).toBe("12500");
  });
});

it.each([
  [8.5, "es", "", "8,5"],
  [8.5, "en", "", "8.5"],
  [8.5, "es", "MXN", "8.5"],
  [1250.25, "es-AR", "ARS", "1250,25"],
  [40, "es", "", "40"],
])("fills a field with %s in %s", (value, locale, currency, text) => {
  expect(numberForInput(value, locale, currency)).toBe(text);
  expect(tryParseLocaleDecimal(text)).toBe(value);
});
