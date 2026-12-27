import type { Metadata } from "next";
import { cookies, headers } from "next/headers";
import { getServerSiteName, titleWithSite } from "@/lib/instance/siteTitle";
import {
  SITE_OG_TYPE,
  defaultOpenGraphImages,
  siteTwitterDefaults,
} from "@/lib/seo/openGraphImages";
import { guestOgLocale } from "@/lib/seo/guestUrls";
import { OPERATOR_LOCALE_COOKIE } from "@/utils/requestLocale";
import { resolveErrorBoundaryCopyForLocale } from "./errorBoundaryCopy";
import { resolveGuestLocaleFromRequest } from "./guestLocale.server";
import {
  GUEST_LOCALE_COOKIE,
  resolveGuestRequestLocale,
} from "./guestLocaleResolver";
import type { StorefrontLocale } from "./localeRegistry";
import { getChromeTranslation } from "./operatorChromeCatalog";

/** What was looked for: a page, a table (/t) or a venue (/b). */
export type NotFoundKind = "page" | "table" | "venue";

export interface NotFoundCopy {
  locale: StorefrontLocale;
  label: string;
  title: string;
  body: string;
  home: string;
  support: string;
}

/**
 * The language of a 404 page. proxy.ts resolves an address it does not know in
 * the operator tier, so a French browser arrives here as "en", and a Spanish one
 * as "es" whatever the guest chose: unless an operator chose a language or the
 * address has one, the guest's own choice and then the browser decide.
 */
async function notFoundLocale(kind: NotFoundKind): Promise<StorefrontLocale> {
  const requestHeaders = await headers();
  if (
    kind === "page" &&
    (requestHeaders.get("x-payverge-locale") === "en" ||
      requestHeaders.get("x-payverge-locale-in-url") === "0")
  ) {
    const jar = await cookies();
    if (!jar.get(OPERATOR_LOCALE_COOKIE)) {
      return resolveGuestRequestLocale({
        guestCookie: jar.get(GUEST_LOCALE_COOKIE)?.value,
        acceptLanguage: requestHeaders.get("accept-language"),
      }).locale;
    }
  }
  return (await resolveGuestLocaleFromRequest(undefined)).locale;
}

/** Ready text for a 404 page, resolved on the server. */
export async function getNotFoundCopy(
  kind: NotFoundKind,
): Promise<NotFoundCopy> {
  const locale = await notFoundLocale(kind);
  const copy = resolveErrorBoundaryCopyForLocale(locale);
  const base = { locale, label: copy.notFound, support: copy.contactSupport };
  if (kind === "table") {
    return {
      ...base,
      title: copy.tableNotFoundTitle,
      body: copy.tableNotFoundBody,
      home: copy.goHome,
    };
  }
  if (kind === "venue") {
    return {
      ...base,
      title: copy.venueNotFoundTitle,
      body: copy.venueNotFoundBody,
      home: copy.goHome,
    };
  }
  if (locale === "en" || locale === "es" || locale === "es-AR") {
    const text = (key: string) =>
      getChromeTranslation(`notFound.${key}`, locale) as string;
    return {
      ...base,
      title: text("title"),
      body: text("body"),
      home: text("backToHome"),
    };
  }
  return {
    ...base,
    title: copy.notFoundTitle,
    body: copy.notFoundBody,
    home: copy.goHome,
  };
}

/** Tab title and share card of a 404 page, in the language of its text. */
export async function getNotFoundMetadata(
  kind: NotFoundKind,
): Promise<Metadata> {
  const [copy, siteName] = await Promise.all([
    getNotFoundCopy(kind),
    getServerSiteName(),
  ]);
  const title =
    kind === "page"
      ? `${copy.title} — ${siteName}`
      : titleWithSite(copy.title, siteName);
  return {
    title,
    description: copy.body,
    robots: { index: false, follow: false },
    // Deliberately no canonical and no og:url: the requested URL does not
    // exist, and pointing either at the homepage is what made the 404 look
    // like the product page in the first place.
    openGraph: {
      type: SITE_OG_TYPE,
      siteName,
      locale: guestOgLocale(copy.locale),
      title,
      description: copy.body,
      images: [...defaultOpenGraphImages],
    },
    twitter: siteTwitterDefaults({ title, description: copy.body }),
  };
}
