"use client";

import { useEffect, useState } from "react";
import { usePathname } from "next/navigation";
import { isGuestPath } from "@/utils/guestPath";
import { useSimpleLocale } from "./OperatorLocaleProvider";
import { readGuestLocaleCookie } from "./guestLocaleResolver";
import { isSupportedLocale, type Locale } from "./localeRegistry";

/** Collapse any guest/storefront tag to the operator message set. */
export function chromeCopyLocale(locale: string): Locale {
  if (isSupportedLocale(locale)) return locale;
  const short = (locale || "en").toLowerCase().split(/[-_]/)[0];
  if (short === "es") return "es";
  return "en";
}

/** Every diner page, also under /es and /es-ar. */
export function isGuestPublicPath(pathname: string): boolean {
  return isGuestPath(pathname);
}

/**
 * Locale for root a11y chrome that sits above GuestTranslationProvider
 * (skip link, NextUI Dismiss/Close). Operator URL locale wins on marketing
 * and dashboard routes; guest-table in-app switches win via
 * `guestLanguageChange` and the guest cookie on diner surfaces (#26).
 *
 * `requestLocale` is the language the server built this diner page in. It
 * already weighs `?lang=` over the cookie, so it wins over the cookie here.
 */
export function useChromeLocale(requestLocale?: string | null): string {
  const { locale: operatorLocale } = useSimpleLocale();
  const [guestLocale, setGuestLocale] = useState<string | null>(
    requestLocale || null,
  );

  useEffect(() => {
    if (typeof window === "undefined") return;

    if (!requestLocale && isGuestPublicPath(window.location.pathname)) {
      const cookie = readGuestLocaleCookie();
      if (cookie) setGuestLocale(cookie);
    }

    const onGuestLanguageChange = (event: Event) => {
      const language = (event as CustomEvent<{ language?: string }>).detail
        ?.language;
      if (typeof language === "string" && language.trim()) {
        setGuestLocale(language);
      }
    };

    window.addEventListener("guestLanguageChange", onGuestLanguageChange);
    return () => {
      window.removeEventListener("guestLanguageChange", onGuestLanguageChange);
    };
    // Only the first page's language counts; later changes arrive as events.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return guestLocale ?? operatorLocale;
}

/**
 * The same for chrome that stays mounted on every route. `requestLocale` is the
 * x-payverge-locale of the first request and counts on diner pages only; the
 * dashboard keeps the operator's own language.
 */
export function usePageChromeLocale(requestLocale?: string | null): string {
  const pathname = usePathname();
  const onGuestPage = !!pathname && isGuestPath(pathname);
  const { locale: operatorLocale } = useSimpleLocale();
  const detected = useChromeLocale(onGuestPage ? requestLocale : null);
  return pathname && !onGuestPage ? operatorLocale : detected;
}
