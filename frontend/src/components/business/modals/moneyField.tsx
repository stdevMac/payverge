"use client";

import React from "react";
import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { getTranslation } from "@/i18n/getTranslation";
import {
  isForeignDollars,
  stripCurrencySign,
  tryParseLocaleDecimal,
} from "@/lib/parseLocaleDecimal";
import { chargesWholeUnits } from "@/lib/currencyUnits";
import { intlLocaleFor, moneyLocale } from "@/utils/intlLocale";
import { deriveCurrencyPrefix } from "../delivery/currencyPrefix";

/**
 * The currency's own sign in front of an amount. Nothing for currencies that
 * only have a code: the field already shows that code at its end.
 */
export function currencyMark(currency: string): React.ReactNode {
  const sign = deriveCurrencyPrefix(currency || "USD", "symbol");
  return sign === currency ? undefined : (
    <span className="text-sm text-ink-500">{sign}</span>
  );
}

/**
 * "12.500" can be twelve and a half or twelve thousand five hundred, so the
 * shared parser refuses it. This is the thousands reading, only to be offered.
 */
export function thousandsReading(text: string, currency: string): number | null {
  if (tryParseLocaleDecimal(text, { currency }) !== null) return null;
  if (isForeignDollars(text, currency)) return null;
  const typed = stripCurrencySign(text);
  return /^[1-9]\d{0,2}[.,]\d{3}$/.test(typed)
    ? Number(typed.replace(/\D/, ""))
    : null;
}

const DID_YOU_MEAN_KEY =
  "businessDashboard.dashboard.menuBuilder.items.didYouMean";

interface PriceSuggestionProps {
  value: string;
  currency: string;
  onAccept: (text: string) => void;
  /** Left out by dialogs that do not use the menu builder's texts. */
  tString?: (key: string, params?: Record<string, string | number>) => string;
}

export function PriceSuggestion({
  value,
  currency,
  onAccept,
  tString,
}: PriceSuggestionProps) {
  const { locale } = useSimpleLocale();
  const amount = thousandsReading(value, currency);
  if (amount === null) return null;
  const digits = chargesWholeUnits(currency) ? 0 : 2;
  const shown = new Intl.NumberFormat(moneyLocale(intlLocaleFor(locale), currency), {
    style: "currency",
    currency: currency || "USD",
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(amount);
  return (
    <button
      type="button"
      onClick={() => onAccept(String(amount))}
      className="inline-flex min-h-11 items-center rounded-lg px-1 text-left text-sm font-semibold text-brand-dark underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-8"
    >
      {tString
        ? tString("items.didYouMean", { amount: shown })
        : getTranslation(DID_YOU_MEAN_KEY, locale, { amount: shown })}
    </button>
  );
}

/** A dish or category name that is taken is allowed, but worth a word. */
export function isNameTaken(
  name: string,
  others: { name: string }[] | undefined,
): boolean {
  const wanted = name.trim().toLocaleLowerCase();
  return (
    wanted !== "" &&
    Boolean(others?.some((o) => o.name.trim().toLocaleLowerCase() === wanted))
  );
}
