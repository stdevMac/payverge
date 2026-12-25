import { formatMoney, formatQuantity } from "./format";

it("never shows a minus in front of zero", () => {
  expect(formatMoney(-0.0004, "ARS", "es-AR")).toBe(formatMoney(0, "ARS", "es-AR"));
  expect(formatMoney(-0, "USD")).toBe("$0.00");
  expect(formatMoney(-0.01, "USD")).toBe("-$0.01");
  expect(formatQuantity(-0.0004)).toBe("0.00");
});

it("writes quantities the way the reader does", () => {
  expect(formatQuantity(1.84, "es-AR")).toBe("1,84");
  expect(formatQuantity(1.84, "en")).toBe("1.84");
});
