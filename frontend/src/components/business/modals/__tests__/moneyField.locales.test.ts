import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";
import { thousandsReading } from "../moneyField";

/** What staff get: the amount itself, or the one offered in "Did you mean". */
const reading = (text: string, currency: string) =>
  tryParseLocaleDecimal(text, { currency }) ?? thousandsReading(text, currency);

const LOCALES: [locale: string, currency: string, cents: boolean][] = [
  ["en-US", "USD", true],
  ["es-AR", "ARS", true],
  ["es-MX", "MXN", true],
  ["de-DE", "EUR", true],
  ["pt-BR", "BRL", true],
  ["ja-JP", "JPY", false],
  ["es-CL", "CLP", false],
];

describe.each(LOCALES)("amounts written in %s, %s", (locale, currency, cents) => {
  const amounts = [
    7, 20, 999, 1500, 20000, 100000, 1250000,
    ...(cents ? [0.5, 32.5, 32.55, 1500.5, 100000.5, 1250000.75] : []),
  ];

  it.each(amounts)("reads %p in every usual spelling", (amount) => {
    const two = { minimumFractionDigits: cents ? 2 : 0 };
    const written = [
      new Intl.NumberFormat(locale).format(amount),
      new Intl.NumberFormat(locale, two).format(amount),
      new Intl.NumberFormat(locale, { ...two, useGrouping: false }).format(
        amount,
      ),
      new Intl.NumberFormat(locale, { style: "currency", currency }).format(
        amount,
      ),
    ];
    for (const text of written) {
      expect([text, reading(text, currency)]).toEqual([text, amount]);
    }
  });
});

it.each([
  ["100.000", "ARS", 100000],
  ["20.000", "ARS", 20000],
  ["1,500", "MXN", 1500],
  ["1.500", "EUR", 1500],
  ["R$ 1.500", "BRL", 1500],
  ["１，５００", "EUR", 1500],
])("offers %p in %s as %p instead of guessing", (text, currency, amount) => {
  expect(tryParseLocaleDecimal(text, { currency })).toBeNull();
  expect(thousandsReading(text, currency)).toBe(amount);
});

it.each([
  ["１５００円", "JPY", 1500],
  ["MX$275.00", "MXN", 275],
  ["12a$5", "MXN", null],
  ["US$20", "USD", 20],
  ["US$20", "ARS", null],
  ["US$ 1.500", "ARS", null],
  ["u$20", "ARS", null],
  ["abc", "ARS", null],
  ["1.50", "JPY", null],
])("reads %p in %s as %p", (text, currency, amount) => {
  expect(reading(text, currency)).toBe(amount);
});
