import { normalizeMoneyInput } from "./alternativePayments";
import { amountExampleFor } from "@/lib/currencyUnits";

describe("normalizeMoneyInput", () => {
  it("takes half a yen only as the exact rest of a bill", () => {
    expect(normalizeMoneyInput("0.5", "JPY", 884.5)).toBeNull();
    expect(normalizeMoneyInput("884.50", "JPY", 884.5)).toBe("884.50");
    expect(normalizeMoneyInput("884", "JPY", 884.5)).toBe("884.00");
    expect(normalizeMoneyInput("0.5", "USD", 884.5)).toBe("0.50");
  });
});

describe("amountExampleFor", () => {
  it("drops the example with cents in every language", () => {
    expect(amountExampleFor("例如 1500 或 1500.50。", "JPY")).toBe("例如 1500。");
    expect(amountExampleFor("example 1500 or 1500.50.", "CLP")).toBe(
      "example 1500.",
    );
    expect(amountExampleFor("example 1500 or 1500.50.", "USD")).toContain("50.");
  });
});
