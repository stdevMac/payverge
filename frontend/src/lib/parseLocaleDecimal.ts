/**
 * Locale-tolerant decimal parsing for user-typed money/number inputs.
 *
 * `parseFloat("5,50")` returns 5 — silently truncating cents for guests in
 * comma-decimal locales (most of the 21 supported guest languages). Worse,
 * treating a lone separator + 3+ fractional digits as thousands (strip sep)
 * corrupts pastes like "12.345" into 12345 (L3-17 1000× class).
 *
 * Rules:
 * 1. Strip currency symbols / spaces; keep digits, `.`, `,`, and a leading `-`.
 * 2. If both `.` and `,` appear: the LAST one is the decimal separator; the
 *    other is thousands grouping.
 * 3. If only one separator character appears more than once: all are thousands
 *    (no fractional part) — e.g. `1.234.567`.
 * 4. If only one separator appears once: it is ALWAYS the decimal separator
 *    (any fractional length). Result is then rounded to `maxFractionDigits`
 *    (default 2). This prevents silent 100×/1000× corruption on paste.
 * 5. Letter+digit mixtures (e.g. `12a34`) are garbage → 0 / null.
 * 6. Magnitudes larger than MAX_SAFE_INTEGER/100 are clamped to that bound.
 *
 * Money fields pass `currency`, which replaces rules 2-4 with a strict reading
 * (see parseMoneyCore): "1.500" is 1500 in Chilean pesos, 1.5 in Kuwaiti
 * dinars, and refused where it could be either.
 *
 * `parseLocaleDecimal` returns 0 for garbage (legacy `|| 0` call sites).
 * `tryParseLocaleDecimal` returns null for empty/garbage (validation UX).
 *
 * Pair text inputs with inputMode="decimal" (not type="number") so the browser
 * cannot strip commas before we see them.
 */

import { chargesWholeUnits, usesThreeDecimals } from "@/lib/currencyUnits";

export type ParseLocaleDecimalOptions = {
  /**
   * Currency of a money field. An amount that could be read two ways, or that
   * has more decimals than can be stored, is refused instead of guessed. Pass
   * "" when the currency is unknown; that reads as a two-decimal currency.
   */
  currency?: string;
  /**
   * Locale of the person typing. Only used with a three-decimal currency, where
   * "1,250" is 1.25 for a comma-decimal reader and 1250 for the others.
   */
  locale?: string;
  /**
   * In a currency without decimals, round "12.5" to whole units instead of
   * refusing it. For guest fields, where the rounded amount is shown at once.
   */
  roundWholeUnits?: boolean;
  /**
   * Keep "1234.56" in a currency without decimals. For amounts that no guest is
   * charged: supplier invoices, wages, the food cost of a dish.
   */
  allowDecimals?: boolean;
  /** Fractional digits kept after rounding. Default 2 (money cents). */
  maxFractionDigits?: number;
  /**
   * Absolute magnitude clamp. Defaults to floor(MAX_SAFE_INTEGER / 100) so
   * cent-scale money stays representable as an integer number of cents.
   */
  maxAbs?: number;
};

const DEFAULT_MAX_FRAC = 2;
const DEFAULT_MAX_ABS = Math.floor(Number.MAX_SAFE_INTEGER / 100);

function roundTo(n: number, places: number): number {
  if (places <= 0) return Math.round(n);
  const f = 10 ** places;
  return Math.round(n * f) / f;
}

function clampAbs(n: number, maxAbs: number): number {
  if (!Number.isFinite(n)) return 0;
  if (n > maxAbs) return maxAbs;
  if (n < -maxAbs) return -maxAbs;
  return n;
}

function localeUsesDecimalComma(locale: string): boolean {
  try {
    return new Intl.NumberFormat(locale.replace(/_/g, "-"))
      .format(1.5)
      .includes(",");
  } catch {
    return false;
  }
}

/**
 * An amount without its currency sign: "R$ 20", "MX$20", "20 €", "1500円".
 * Full-width digits and separators, as Japanese keyboards type them, become
 * plain ones. Letters without a sign stay, so the amount is refused.
 */
export function stripCurrencySign(raw: string): string {
  const { sign, rest } = splitMinus(
    raw.replace(/[\uFF0C\uFF0E\uFF10-\uFF19]/g, (char) =>
      String.fromCharCode(char.charCodeAt(0) - 0xfee0),
    ),
  );
  const amount = rest
    .replace(/^\p{L}{1,3}(?=\p{Sc})/u, "")
    .replace(/\p{Sc}/gu, "")
    .trim()
    .replace(/[円圓元원]$/, "");
  return `${sign}${amount}`.trim();
}

/** "US$20" or "u$20" where another currency is charged: not 20 pesos. */
export function isForeignDollars(raw: string, currency: string): boolean {
  return (
    currency !== "" &&
    !currency.startsWith("USD") &&
    /^US?\$/i.test(splitMinus(raw).rest)
  );
}

/**
 * The leading minus and the text after it, both without outer spaces. Trimmed
 * here rather than with `\s*` in a pattern, which is slow on many spaces.
 */
function splitMinus(raw: string): { sign: string; rest: string } {
  const text = raw.trim();
  return text.startsWith("-")
    ? { sign: "-", rest: text.slice(1).trim() }
    : { sign: "", rest: text };
}

/** "1.234.567" and the Indian "1,00,000"; the last group always has 3 digits. */
function isGrouped(text: string, separator: string): boolean {
  const groups = text.split(separator);
  const first = groups[0];
  const last = groups[groups.length - 1];
  const middle = groups.slice(1, -1);
  return (
    first.length >= 1 &&
    first.length <= 3 &&
    last.length === 3 &&
    (middle.every((g) => g.length === 3) ||
      (first.length <= 2 && middle.every((g) => g.length === 2)))
  );
}

/**
 * Money parse. Returns null for anything that has no single safe reading:
 * - "1.500" / "1,500": thousands in a currency without decimals, a decimal in
 *   a three-decimal currency, and refused in every other currency.
 * - More decimals than can be stored ("12.345", or "0.5" yen), or groups that
 *   are not groups ("1.2.3"), are refused rather than rounded or glued together.
 */
function parseMoneyCore(
  raw: string,
  currency: string,
  opts: ParseLocaleDecimalOptions,
): number | null {
  if (isForeignDollars(raw, currency)) return null;
  const unsigned = stripCurrencySign(raw);
  const negative = unsigned.startsWith("-");
  const body = (negative ? unsigned.slice(1).trim() : unsigned)
    .replace(/\s/g, " ")
    .replace(/\u2019/g, "'");
  if (!/\d/.test(body) || /[^\d.,' ]/.test(body)) return null;

  const separators = body.match(/\D/g) ?? [];
  const kinds = new Set(separators);
  const last = separators[separators.length - 1] ?? "";

  let whole = body;
  let fraction = "";
  if (separators.length === 1 && (last === "." || last === ",")) {
    const [before, after] = body.split(last);
    const looksGrouped =
      /^\d{1,3}$/.test(before) && Number(before) > 0 && after.length === 3;
    if (looksGrouped && !chargesWholeUnits(currency)) {
      const isDecimal =
        usesThreeDecimals(currency) &&
        (last === "." || localeUsesDecimalComma(opts.locale ?? "en"));
      if (!isDecimal) return null;
    }
    if (!looksGrouped || usesThreeDecimals(currency)) {
      whole = before;
      fraction = after;
    }
  } else if (kinds.size === 1) {
    if (!isGrouped(body, last)) return null;
  } else if (kinds.size === 2) {
    // Grouping first, then one decimal separator: "1.234,56".
    const at = body.lastIndexOf(last);
    whole = body.slice(0, at);
    fraction = body.slice(at + 1);
    const group = separators[0] ?? "";
    if (last === " " || last === "'" || whole.includes(last)) return null;
    if (!isGrouped(whole, group)) return null;
  } else if (kinds.size > 2) {
    return null;
  }

  let maxFrac = opts.maxFractionDigits ?? DEFAULT_MAX_FRAC;
  // Finer fields (the cost of a gram) keep their decimals in any currency.
  const wholeUnits =
    !opts.allowDecimals &&
    maxFrac <= DEFAULT_MAX_FRAC &&
    chargesWholeUnits(currency);
  if (wholeUnits && !opts.roundWholeUnits) maxFrac = 0;
  fraction = fraction.replace(/0+$/, "");
  if (fraction.length > maxFrac) return null;

  const value = Number(`${whole.replace(/\D/g, "") || "0"}.${fraction || "0"}`);
  if (value > (opts.maxAbs ?? DEFAULT_MAX_ABS)) return null;
  const charged = wholeUnits ? Math.round(value) : value;
  return negative && charged !== 0 ? -charged : charged;
}

/**
 * Core parse. Returns `{ ok:false }` for empty/garbage; `{ ok:true, value }`
 * for a successful parse (including 0).
 */
function parseCore(
  raw: string,
  opts?: ParseLocaleDecimalOptions,
): { ok: true; value: number } | { ok: false } {
  if (typeof raw !== "string") return { ok: false };
  if (opts?.currency !== undefined) {
    const value = parseMoneyCore(raw, opts.currency, opts);
    return value === null ? { ok: false } : { ok: true, value };
  }

  const maxFrac =
    opts?.maxFractionDigits === undefined
      ? DEFAULT_MAX_FRAC
      : Math.max(0, Math.floor(opts.maxFractionDigits));
  const maxAbs =
    opts?.maxAbs === undefined ? DEFAULT_MAX_ABS : Math.abs(opts.maxAbs);

  const trimmed = raw.trim();
  if (!trimmed) return { ok: false };

  // Pure letters / no digits → garbage.
  if (!/\d/.test(trimmed)) return { ok: false };

  // Strip currency symbols and whitespace first, then refuse any remaining
  // letter/other junk (so "12a34", "12,3a", "12a" never silently strip to a
  // wrong integer). Currency marks themselves are allowed and dropped.
  const withoutCurrency = trimmed.replace(/[\s$€£¥₹₽₩¢]/gu, "");
  if (/[^\d.,-]/.test(withoutCurrency)) return { ok: false };

  const s = withoutCurrency.replace(/[^\d.,-]/g, "");
  if (!s || !/\d/.test(s)) return { ok: false };

  // Only a single LEADING minus is a sign. A hyphen anywhere else ("12-34",
  // "5-") is garbage — stripping it would silently concatenate the digits.
  const negative = s.startsWith("-");
  const body = negative ? s.slice(1) : s;
  if (!body || !/\d/.test(body)) return { ok: false };

  // Any remaining non-digit non-separator (incl. interior/trailing "-") means
  // garbage survived.
  if (/[^\d.,]/.test(body)) return { ok: false };

  const commas = (body.match(/,/g) || []).length;
  const dots = (body.match(/\./g) || []).length;

  let intPart: string;
  let fracPart = "";

  if (commas > 0 && dots > 0) {
    // Both present: last separator is decimal.
    const lastComma = body.lastIndexOf(",");
    const lastDot = body.lastIndexOf(".");
    const sepIndex = Math.max(lastComma, lastDot);
    intPart = body.slice(0, sepIndex).replace(/[^\d]/g, "");
    fracPart = body.slice(sepIndex + 1).replace(/[^\d]/g, "");
  } else if (commas > 1 || dots > 1) {
    // Repeated same separator → pure thousands grouping.
    intPart = body.replace(/[^\d]/g, "");
    fracPart = "";
  } else if (commas === 1 || dots === 1) {
    // Single separator, once → always decimal (any frac length).
    const sep = commas === 1 ? "," : ".";
    const sepIndex = body.indexOf(sep);
    intPart = body.slice(0, sepIndex).replace(/[^\d]/g, "");
    fracPart = body.slice(sepIndex + 1).replace(/[^\d]/g, "");
  } else {
    intPart = body.replace(/[^\d]/g, "");
    fracPart = "";
  }

  if (!intPart && !fracPart) return { ok: false };

  const num = parseFloat(`${intPart || "0"}.${fracPart || "0"}`);
  if (!Number.isFinite(num)) return { ok: false };

  const signed = negative ? -num : num;
  const rounded = roundTo(signed, maxFrac);
  return { ok: true, value: clampAbs(rounded, maxAbs) };
}

/**
 * Parse a locale-typed decimal. Returns 0 for empty/garbage (legacy `|| 0`
 * call-site semantics). Prefer `tryParseLocaleDecimal` when validation needs
 * to distinguish invalid input from zero.
 */
export function parseLocaleDecimal(
  raw: string,
  opts?: ParseLocaleDecimalOptions,
): number {
  const result = parseCore(raw, opts);
  return result.ok ? result.value : 0;
}

/**
 * Strict parse for form validation. Returns `null` for empty, whitespace,
 * or garbage; otherwise the rounded number (including 0).
 */
export function tryParseLocaleDecimal(
  raw: string,
  opts?: ParseLocaleDecimalOptions,
): number | null {
  const result = parseCore(raw, opts);
  return result.ok ? result.value : null;
}

/**
 * An amount that guests are charged. Only the `saved` amount may have more
 * decimals than the currency allows: an older version stored it, and it must not
 * stop the rest of the dish or bill from being edited or paid.
 */
export function parseChargedAmount(
  raw: string,
  currency: string,
  saved?: number | null,
): number | null {
  if (saved != null) {
    // The field shows the saved amount in full or with two decimals.
    if (raw.trim() === String(saved)) return saved;
    const shown = tryParseLocaleDecimal(raw, { currency, allowDecimals: true });
    if (shown === Number(saved.toFixed(2))) return saved;
  }
  return tryParseLocaleDecimal(raw, { currency });
}

/**
 * A count without decimals: loyalty points, minutes. "1.500" and "1,500" are
 * both 1500 here; "12.5" is refused. Read like a currency without decimals.
 */
export function tryParseWholeNumber(raw: string): number | null {
  return tryParseLocaleDecimal(raw, { currency: "JPY" });
}
