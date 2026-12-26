import {
  tryParseWholeNumber,
  parseLocaleDecimal,
  parseChargedAmount, tryParseLocaleDecimal,
} from "./parseLocaleDecimal";

/**
 * Exhaustive suite for the locale-aware number parser.
 * Covers the three silent data-corruption classes (L5-36 / L5-13 / L3-17)
 * plus garbage, empty, negatives, and bound overflow.
 */
describe("parseLocaleDecimal", () => {
  describe("comma decimals (es/fr/de/… — L5-36, L5-13)", () => {
    it.each([
      ["12,34", 12.34], // L5-36 cost-per-unit
      ["2,5", 2.5], // L5-13 loyalty points-rate
      ["5,50", 5.5],
      ["0,75", 0.75],
      ["0,1", 0.1],
      ["  7,9 ", 7.9],
      ["€5,50", 5.5],
      ["$12,34", 12.34],
    ])("parses %p as %p", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
    });
  });

  describe("dot decimals", () => {
    it.each([
      ["12.34", 12.34],
      ["5.50", 5.5],
      ["5", 5],
      ["0.75", 0.75],
    ])("parses %p as %p", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
    });
  });

  describe(">2 fractional digits must NOT strip the separator (L3-17)", () => {
    it.each([
      // Paste with 3+ decimals: keep magnitude, round to 2 places.
      ["12.345", 12.35],
      ["12,345", 12.35], // same when comma is the decimal
      ["10.999", 11],
      ["0.001", 0],
      ["99.999", 100],
      ["1.2345", 1.23],
    ])("parses %p as %p (not 1000× integer)", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
      // Explicit anti-corruption: must not equal the digit-stripped integer.
      const stripped = Number(String(raw).replace(/[^\d-]/g, ""));
      expect(parseLocaleDecimal(raw)).not.toBe(stripped);
    });
  });

  describe("thousands grouping (both separators or repeated same)", () => {
    it.each([
      ["1.234,56", 1234.56], // EU thousands + comma decimal
      ["1,234.56", 1234.56], // EN thousands + dot decimal
      ["1.234.567", 1234567], // repeated dot = thousands only
      ["1,234,567", 1234567], // repeated comma = thousands only
      ["1.234.567,89", 1234567.89],
      ["1,234,567.89", 1234567.89],
    ])("parses %p as %p", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
    });
  });

  describe("lone 3-digit group is a decimal (not silent thousands)", () => {
    // Single separator + 3 digits after is ambiguous (EU thousands vs 3-dp).
    // Prefer decimal so money pastes never 1000×-corrupt; operators type 1234
    // bare when they mean one thousand two hundred thirty-four.
    it.each([
      ["1.234", 1.23],
      ["1,234", 1.23],
    ])("parses %p as %p", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
    });
  });

  describe("empty / garbage → 0 (legacy || 0 semantics)", () => {
    it.each([["abc"], [""], ["   "], ["€"], ["--"], [",,"], [".."]])(
      "parses %p as 0",
      (raw) => {
        expect(parseLocaleDecimal(raw)).toBe(0);
      },
    );

    it("non-string input returns 0", () => {
      // @ts-expect-error intentional
      expect(parseLocaleDecimal(null)).toBe(0);
      // @ts-expect-error intentional
      expect(parseLocaleDecimal(undefined)).toBe(0);
      // @ts-expect-error intentional
      expect(parseLocaleDecimal(12.34)).toBe(0);
    });
  });

  describe("trailing separator and partials", () => {
    it.each([
      ["5,", 5],
      ["5.", 5],
      [",5", 0.5],
      [".5", 0.5],
    ])("parses %p as %p", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
    });
  });

  describe("negatives", () => {
    it.each([
      ["-3,25", -3.25],
      ["-3.25", -3.25],
      ["-12,34", -12.34],
      ["-0,5", -0.5],
    ])("parses %p as %p", (raw, expected) => {
      expect(parseLocaleDecimal(raw)).toBe(expected);
    });
  });

  describe("hyphens anywhere but a single leading minus are garbage", () => {
    it.each([["12-34"], ["1-2"], ["12--34"], ["--5"], ["5-"], ["-12-34"]])(
      "rejects %p as 0",
      (raw) => {
        expect(parseLocaleDecimal(raw)).toBe(0);
      },
    );

    it("tryParse returns null, not a stripped integer", () => {
      expect(tryParseLocaleDecimal("12-34")).toBeNull();
      expect(tryParseLocaleDecimal("5-")).toBeNull();
    });

    it("still accepts a single leading minus", () => {
      expect(parseLocaleDecimal("-12,34")).toBe(-12.34);
      expect(tryParseLocaleDecimal("-7")).toBe(-7);
    });
  });

  describe("bound / overflow", () => {
    it("clamps absurd magnitudes to Number.MAX_SAFE_INTEGER cents floor", () => {
      // Larger than what money fields should ever hold — must stay finite.
      const n = parseLocaleDecimal("999999999999999999999");
      expect(Number.isFinite(n)).toBe(true);
      expect(Math.abs(n)).toBeLessThanOrEqual(Number.MAX_SAFE_INTEGER / 100);
    });

    it("rejects mixed letter-digit garbage as 0", () => {
      expect(parseLocaleDecimal("12a34")).toBe(0);
      expect(parseLocaleDecimal("12,3a")).toBe(0);
    });
  });

  describe("maxFractionDigits option", () => {
    it("defaults to 2 places", () => {
      expect(parseLocaleDecimal("1,239")).toBe(1.24);
    });

    it("can keep more places when requested", () => {
      expect(parseLocaleDecimal("1,2345", { maxFractionDigits: 4 })).toBe(1.2345);
      expect(parseLocaleDecimal("2,5", { maxFractionDigits: 1 })).toBe(2.5);
    });
  });
});

describe("tryParseLocaleDecimal", () => {
  it("returns null for empty / whitespace", () => {
    expect(tryParseLocaleDecimal("")).toBeNull();
    expect(tryParseLocaleDecimal("   ")).toBeNull();
  });

  it("returns null for garbage", () => {
    expect(tryParseLocaleDecimal("abc")).toBeNull();
    expect(tryParseLocaleDecimal("12a")).toBeNull();
    expect(tryParseLocaleDecimal(",,")).toBeNull();
  });

  it("returns the number for valid locale decimals", () => {
    expect(tryParseLocaleDecimal("12,34")).toBe(12.34);
    expect(tryParseLocaleDecimal("2,5")).toBe(2.5);
    expect(tryParseLocaleDecimal("12.345")).toBe(12.35);
    expect(tryParseLocaleDecimal("-1,5")).toBe(-1.5);
  });

  it("does not treat 0 as null", () => {
    expect(tryParseLocaleDecimal("0")).toBe(0);
    expect(tryParseLocaleDecimal("0,00")).toBe(0);
  });
});

describe("money fields (currency option)", () => {
  // [typed, CLP (0 decimals), ARS (2 decimals), KWD (3 decimals)]
  const cases: Array<[string, number | null, number | null, number | null]> = [
    ["1500", 1500, 1500, 1500],
    ["1,500", 1500, null, null],
    ["1.500", 1500, null, 1.5],
    ["1,50", null, 1.5, 1.5],
    ["1.50", null, 1.5, 1.5],
    ["1,5", null, 1.5, 1.5],
    ["15.000", 15000, null, 15],
    ["15,000", 15000, null, null],
    ["1.250", 1250, null, 1.25],
    ["1.255", 1255, null, null],
    ["1.234,56", null, 1234.56, 1234.56],
    ["1,234.56", null, 1234.56, 1234.56],
    ["1,234.560", null, 1234.56, 1234.56],
    ["1,234.567", null, null, null],
    ["1.234.567", 1234567, 1234567, 1234567],
    ["1,00,000", 100000, 100000, 100000],
    ["1 500", 1500, 1500, 1500],
    ["1\u202f500,50", null, 1500.5, 1500.5],
    ["1\u2019500.50", null, 1500.5, 1500.5],
    ["1500.00", 1500, 1500, 1500],
    ["1500.000", 1500, 1500, 1500],
    ["12.3456", null, null, null],
    ["0.500", null, 0.5, 0.5],
    ["0,005", null, null, null],
    [".5", null, 0.5, 0.5],
    ["5,", 5, 5, 5],
    ["$ 1500", 1500, 1500, 1500],
    ["-1.50", null, -1.5, -1.5],
    ["0", 0, 0, 0],
    // Not a number, or groups that do not add up.
    ["", null, null, null],
    ["abc", null, null, null],
    ["12a34", null, null, null],
    ["12-34", null, null, null],
    ["1.2.3", null, null, null],
    ["1.50,25", null, null, null],
    ["1 50", null, null, null],
    ["1.234,56.7", null, null, null],
    ["999999999999999999999", null, null, null],
  ];

  it.each(cases)("%p is %p CLP, %p ARS, %p KWD", (raw, clp, ars, kwd) => {
    expect(tryParseLocaleDecimal(raw, { currency: "CLP" })).toBe(clp);
    expect(tryParseLocaleDecimal(raw, { currency: "ARS" })).toBe(ars);
    expect(tryParseLocaleDecimal(raw, { currency: "KWD" })).toBe(kwd);
  });

  it.each(["CLP", "COP", "JPY", "PYG", "krw"])(
    "reads one group of three as thousands in %s",
    (currency) => {
      expect(tryParseLocaleDecimal("15.000", { currency })).toBe(15000);
      expect(tryParseLocaleDecimal("15,000", { currency })).toBe(15000);
    },
  );

  it.each(["USD", "EUR", "MXN", "BRL", "IQD", ""])(
    "refuses one group of three in %p",
    (currency) => {
      expect(tryParseLocaleDecimal("1.500", { currency })).toBeNull();
      expect(tryParseLocaleDecimal("1,500", { currency })).toBeNull();
    },
  );

  it("reads a comma by the typist's locale only for three-decimal currencies", () => {
    expect(tryParseLocaleDecimal("1,250", { currency: "TND", locale: "fr" })).toBe(1.25);
    expect(tryParseLocaleDecimal("1,250", { currency: "TND", locale: "en" })).toBeNull();
    expect(tryParseLocaleDecimal("1,250", { currency: "EUR", locale: "fr" })).toBeNull();
  });

  it("keeps finer decimals when the field stores them", () => {
    const opts = { currency: "ARS", maxFractionDigits: 6 };
    expect(tryParseLocaleDecimal("0.0035", opts)).toBe(0.0035);
    expect(tryParseLocaleDecimal("1.1250", opts)).toBe(1.125);
    expect(tryParseLocaleDecimal("1.125", opts)).toBeNull();
  });
});

describe("currencies without decimals", () => {
  it("refuses half a yen but keeps grouping and finer cost fields", () => {
    expect(tryParseLocaleDecimal("0.5", { currency: "JPY" })).toBeNull();
    expect(tryParseLocaleDecimal("555,5", { currency: "CLP" })).toBeNull();
    expect(
      tryParseLocaleDecimal("0.5", { currency: "JPY", maxFractionDigits: 2 }),
    ).toBeNull();
    expect(tryParseLocaleDecimal("12.00", { currency: "JPY" })).toBe(12);
    expect(
      tryParseLocaleDecimal("12.5", { currency: "JPY", roundWholeUnits: true }),
    ).toBe(13);
    expect(tryParseLocaleDecimal("1.500", { currency: "CLP" })).toBe(1500);
    expect(
      tryParseLocaleDecimal("0.0125", { currency: "JPY", maxFractionDigits: 6 }),
    ).toBe(0.0125);
  });

  it("keeps cents where no guest is charged, with the same grouping", () => {
    const opts = { currency: "COP", allowDecimals: true };
    expect(tryParseLocaleDecimal("1234.56", opts)).toBe(1234.56);
    expect(tryParseLocaleDecimal("1.234,56", opts)).toBe(1234.56);
    expect(tryParseLocaleDecimal("1.500", opts)).toBe(1500);
    expect(tryParseLocaleDecimal("1.2345", opts)).toBeNull();
  });

  it("accepts only the saved amount with decimals as a charge", () => {
    expect(parseChargedAmount("12.50", "JPY", 12.5)).toBe(12.5);
    expect(parseChargedAmount("12,50", "JPY", 12.5)).toBe(12.5);
    expect(parseChargedAmount("12.60", "JPY", 12.5)).toBeNull();
    expect(parseChargedAmount("12.50", "JPY")).toBeNull();
    expect(parseChargedAmount("13", "JPY", 12.5)).toBe(13);
  });

  it("keeps a saved amount with a third decimal, as shown in full or rounded", () => {
    expect(parseChargedAmount("1.234", "KWD", 1.234)).toBe(1.234);
    expect(parseChargedAmount("1.23", "KWD", 1.234)).toBe(1.234);
    expect(parseChargedAmount("12.345", "USD", 12.345)).toBe(12.345);
    expect(parseChargedAmount("1.24", "KWD", 1.234)).toBe(1.24);
    expect(parseChargedAmount("1.500", "CLP", 900)).toBe(1500);
  });

  it("reads long runs of spaces quickly", () => {
    const spaces = " ".repeat(100_000);
    const started = Date.now();
    for (const text of [`${spaces}x`, `-${spaces}x`, `1${spaces}x`, `円${spaces}x`]) {
      expect(tryParseLocaleDecimal(text, { currency: "ARS" })).toBeNull();
    }
    expect(tryParseLocaleDecimal(`-${spaces}R$${spaces}20`, { currency: "BRL" })).toBe(-20);
    // The former patterns took seconds here.
    expect(Date.now() - started).toBeLessThan(1_000);
  });
});

describe("tryParseWholeNumber", () => {
  it.each([
    ["1.500", 1500],
    ["1,500", 1500],
    ["1 500", 1500],
    ["40", 40],
    ["12.5", null],
    ["12,5", null],
    ["", null],
    ["abc", null],
  ])("reads %p as %p", (raw, value) => {
    expect(tryParseWholeNumber(raw)).toBe(value);
  });
});
