"use client";

import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import type { Locale } from "@/i18n/localeRegistry";

/** Spanish as this browser writes it: Argentine browsers get es-AR. */
function browserSpanish(): Locale {
  const languages =
    typeof navigator === "undefined" ? [] : navigator.languages ?? [];
  const spanish = languages.find((tag) => /^es\b/i.test(tag));
  return spanish?.toLowerCase() === "es-ar" ? "es-AR" : "es";
}

/**
 * One link to the other language, written in that language. Sign-in never
 * switches by itself on the browser's language (#617), so it has to be offered.
 */
export function LanguageLink({ className = "" }: { className?: string }) {
  const { locale, setLocale } = useSimpleLocale();
  const isSpanish = locale.startsWith("es");

  return (
    <button
      type="button"
      lang={isSpanish ? "en" : "es"}
      onClick={() => setLocale(isSpanish ? "en" : browserSpanish())}
      className={`inline-flex min-h-11 items-center rounded-md px-2 text-sm font-medium text-brand hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand ${className}`}
    >
      {isSpanish ? "English" : "Español"}
    </button>
  );
}
