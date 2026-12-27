import {
  ambiguousQuantityChoices,
  inventoryCostText,
  parseInventoryDecimal,
} from "../inventoryDecimal";
import { applyDecimalBlur } from "@/components/ui/DecimalInput";

describe("stock quantities", () => {
  it.each(["1.500", "1,500", "999.999"])("refuses %s, which has two readings", (raw) => {
    expect(parseInventoryDecimal(raw)).toBeNull();
  });

  it("offers both ways to write what was meant, and reads them", () => {
    const choices = ambiguousQuantityChoices("1.500");
    expect(choices).toEqual({ decimal: "1.5000", thousands: "1500" });
    expect(parseInventoryDecimal(choices!.decimal)).toBe(1.5);
    expect(parseInventoryDecimal(choices!.thousands)).toBe(1500);
  });

  it.each([
    ["0.125", 0.125],
    ["0,125", 0.125],
    ["1.500,25", 1500.25],
    ["1,500.25", 1500.25],
    ["2,5", 2.5],
    ["1500", 1500],
  ])("reads %s", (raw, value) => {
    expect(parseInventoryDecimal(raw)).toBe(value);
  });

  it.each(["en", "es", "es-AR"])("reads back every stored value it prints (%s)", (locale) => {
    for (const value of [1500, 1.125, 0.125, 12.5, 1500.125, 999.999, 0.000001, -1.125]) {
      const text = inventoryCostText(value, locale, "EUR");
      expect(parseInventoryDecimal(text)).toBe(value);
      // And after the field was left.
      const left = applyDecimalBlur(text, { currency: "", maxFractionDigits: 6 });
      expect(parseInventoryDecimal(left.text)).toBe(value);
    }
  });
});
