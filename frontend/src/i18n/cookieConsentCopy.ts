/**
 * Provider-free cookie-banner copy for all storefront locales (NEW-3).
 *
 * CookieConsent sits in the root layout above GuestTranslationProvider, so
 * it cannot use useGuestTranslation(). The banner passes the language of the
 * page (usePageChromeLocale); this loads the slim catalog for it.
 * English is bundled statically; the other storefront locales load on demand.
 */

import { defaultLocale, normalizeGuestLangParam } from "./localeRegistry";

import enCookies from "./cookie-consent/en.json";

export type CookieBannerCopy = {
  title: string;
  description: string;
  /** One full sentence for the compact banner. */
  shortDescription: string;
  acceptAll: string;
  declineAll: string;
  customize: string;
  essentialLabel: string;
  essentialDescription: string;
  analyticsLabel: string;
  analyticsDescription: string;
  marketingLabel: string;
  marketingDescription: string;
  savePreferences: string;
  privacyLink: string;
  closeLabel: string;
  preferences: string;
};

type CookieTree = {
  banner: Omit<CookieBannerCopy, "preferences">;
  footer: { preferences: string };
};

type CookieTreeModule = { default: CookieTree };

const enTree = enCookies as CookieTree;

const loadedCopy = new Map<string, CookieBannerCopy>();

const cookieConsentLoaders: Record<string, () => Promise<CookieTreeModule>> = {
  ar: () => import("./cookie-consent/ar.json"),
  da: () => import("./cookie-consent/da.json"),
  de: () => import("./cookie-consent/de.json"),
  es: () => import("./cookie-consent/es.json"),
  "es-AR": () => import("./cookie-consent/es-AR.json"),
  fr: () => import("./cookie-consent/fr.json"),
  hi: () => import("./cookie-consent/hi.json"),
  it: () => import("./cookie-consent/it.json"),
  ja: () => import("./cookie-consent/ja.json"),
  ko: () => import("./cookie-consent/ko.json"),
  nl: () => import("./cookie-consent/nl.json"),
  no: () => import("./cookie-consent/no.json"),
  pl: () => import("./cookie-consent/pl.json"),
  pt: () => import("./cookie-consent/pt.json"),
  ru: () => import("./cookie-consent/ru.json"),
  sv: () => import("./cookie-consent/sv.json"),
  th: () => import("./cookie-consent/th.json"),
  tr: () => import("./cookie-consent/tr.json"),
  vi: () => import("./cookie-consent/vi.json"),
  zh: () => import("./cookie-consent/zh.json"),
};

function flattenCookies(tree: CookieTree): CookieBannerCopy {
  return {
    ...tree.banner,
    preferences: tree.footer.preferences,
  };
}

function treeFromModule(mod: CookieTreeModule): CookieTree | undefined {
  const tree =
    mod && typeof mod.default === "object" && mod.default
      ? mod.default
      : (mod as unknown as CookieTree);
  if (!tree?.banner || typeof tree.footer?.preferences !== "string") {
    return undefined;
  }
  return tree;
}

/** Sync English banner copy. Used when a locale is unknown or fails to load. */
function englishCookieConsentCopy(): CookieBannerCopy {
  return flattenCookies(enTree);
}

/**
 * Load banner copy for the resolved locale. Unknown locales and failed loads
 * fall back to English.
 */
export async function loadCookieConsentCopy(
  requestedLocale: string,
): Promise<{ locale: string; copy: CookieBannerCopy }> {
  const locale = normalizeGuestLangParam(requestedLocale) ?? defaultLocale;
  const cached = loadedCopy.get(locale);
  if (cached) {
    return { locale, copy: cached };
  }

  const englishResult = (): { locale: string; copy: CookieBannerCopy } => {
    const existing = loadedCopy.get(defaultLocale);
    if (existing) return { locale: defaultLocale, copy: existing };
    const copy = englishCookieConsentCopy();
    loadedCopy.set(defaultLocale, copy);
    return { locale: defaultLocale, copy };
  };

  if (locale === defaultLocale) {
    return englishResult();
  }

  const loader = cookieConsentLoaders[locale];
  if (!loader) {
    return englishResult();
  }

  try {
    const tree = treeFromModule(await loader());
    if (!tree) return englishResult();
    const copy = flattenCookies(tree);
    loadedCopy.set(locale, copy);
    return { locale, copy };
  } catch {
    return englishResult();
  }
}

/** Required dotted keys under guest-messages.*.cookies (for locale guards). */
export const COOKIE_CONSENT_GUEST_KEYS = [
  "cookies.banner.title",
  "cookies.banner.description",
  "cookies.banner.shortDescription",
  "cookies.banner.acceptAll",
  "cookies.banner.declineAll",
  "cookies.banner.customize",
  "cookies.banner.essentialLabel",
  "cookies.banner.essentialDescription",
  "cookies.banner.analyticsLabel",
  "cookies.banner.analyticsDescription",
  "cookies.banner.marketingLabel",
  "cookies.banner.marketingDescription",
  "cookies.banner.savePreferences",
  "cookies.banner.privacyLink",
  "cookies.banner.closeLabel",
  "cookies.footer.preferences",
] as const;
