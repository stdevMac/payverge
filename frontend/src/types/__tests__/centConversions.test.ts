import {
  amountMicroToDollars,
  asMoneyString,
  dollarsToAmountMicro,
  formatUSDCAmount,
  normalizeMoneyInput,
} from "@/types/alternativePayments";
import {
  asDollars,
  centsToDollars,
  dollarsToCents,
  roundDollars,
  wholeCents,
} from "@/types/money";
import { percentageCharge } from "@/utils/guestCurrencyFormatter";

const MAX_CENTS = 200_000; // 2000.00

/** The exact decimal text of an integer number of cents, without floats. */
function centText(cents: number): string {
  const digits = String(cents).padStart(3, "0");
  return `${digits.slice(0, -2)}.${digits.slice(-2)}`;
}

/** Every cent value from 0.01 to 2000.00 that `check` gets wrong. */
function failures(check: (cents: number, text: string) => boolean): string[] {
  const failed: string[] = [];
  for (let cents = 1; cents <= MAX_CENTS; cents++) {
    const text = centText(cents);
    let ok = false;
    try {
      ok = check(cents, text);
    } catch {
      // A throw is a refusal: the guest or staff could not send this amount.
    }
    if (!ok) failed.push(text);
  }
  return failed;
}

describe("every cent value from 0.01 to 2000.00", () => {
  it("is accepted as a payment amount", () => {
    expect(
      failures((_cents, text) => asMoneyString(Number(text)) === text),
    ).toEqual([]);
  });

  it("is accepted when it is what remains after a partial payment", () => {
    // 36.77 - 5.10 style residue, small and large.
    expect(
      failures((cents, text) =>
        [5.1, 1234.56, 99_999_999.99].every(
          (paid) =>
            asMoneyString(
              (cents + Math.round(paid * 100)) / 100 - paid,
            ) === text,
        ),
      ),
    ).toEqual([]);
  });

  it("is accepted as typed text, with either decimal separator", () => {
    expect(
      failures(
        (_cents, text) =>
          asMoneyString(normalizeMoneyInput(text)!) === text &&
          asMoneyString(normalizeMoneyInput(text.replace(".", ","))!) === text,
      ),
    ).toEqual([]);
  });

  it("survives the conversions to cents and micro-units", () => {
    expect(
      failures((cents, text) => {
        const dollars = asDollars(Number(text));
        const micro = dollarsToAmountMicro(dollars);
        return (
          wholeCents(dollars) === cents &&
          dollarsToCents(dollars) === cents &&
          centsToDollars(dollarsToCents(dollars)) === dollars &&
          roundDollars(dollars) === dollars &&
          micro === String(cents * 10_000) &&
          amountMicroToDollars(micro) === dollars &&
          formatUSDCAmount(micro) === text
        );
      }),
    ).toEqual([]);
  });

  it.each([5, 8.875, 10, 15, 19, 21])(
    "gets the same %s%% charge as the backend",
    (rate) => {
      const milliPercent = BigInt(Math.round(rate * 1000));
      const share = (cents: number, denominator: bigint) =>
        Number(
          (BigInt(cents) * milliPercent + denominator / BigInt(2)) /
            denominator,
        );
      expect(
        failures((cents, text) => {
          const amount = Number(text);
          return (
            percentageCharge(amount, rate, "USD") ===
              share(cents, BigInt(100_000)) / 100 &&
            percentageCharge(amount, rate, "KWD") ===
              share(cents, BigInt(100_000)) / 100 &&
            percentageCharge(amount, rate, "JPY") ===
              share(cents, BigInt(10_000_000))
          );
        }),
      ).toEqual([]);
    },
  );
});

describe("amounts in other currencies", () => {
  it("accepts whole amounts of a currency without cents", () => {
    // JPY, CLP, COP and the like use the same two-decimal wire format.
    for (const amount of [1, 500, 1980, 12_350, 9_999_999, 1_250_000_000]) {
      expect(asMoneyString(amount)).toBe(`${amount}.00`);
    }
  });

  it("refuses the third decimal of KWD, BHD or TND instead of rounding it", () => {
    // Amounts are stored in hundredths, so 1.234 cannot be recorded.
    for (const amount of [1.234, 0.005, 19.815, 1999.999]) {
      expect(wholeCents(amount)).toBeNull();
      expect(() => asMoneyString(amount)).toThrow("cents precision");
      expect(() => asMoneyString(String(amount))).toThrow("cents precision");
      expect(normalizeMoneyInput(String(amount))).toBeNull();
    }
    expect(asMoneyString(1.23)).toBe("1.23");
  });

  it("accepts cents on amounts whose float spacing is wide", () => {
    for (const text of ["99999999.99", "200000000.29", "12345678901.23"]) {
      expect(asMoneyString(Number(text))).toBe(text);
    }
  });

  it("still refuses amounts that are not money", () => {
    for (const amount of [0, -1, 0.001]) {
      expect(() => asMoneyString(amount)).toThrow();
    }
    for (const amount of [Number.NaN, Number.POSITIVE_INFINITY, 1e300]) {
      expect(() => asMoneyString(amount)).toThrow();
    }
  });
});
