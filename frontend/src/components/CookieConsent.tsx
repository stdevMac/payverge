"use client";

import React, {
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import Link from "next/link";
import { Button } from "@nextui-org/react";
import { usePageChromeLocale } from "@/i18n/useChromeLocale";
import {
  loadCookieConsentCopy,
  type CookieBannerCopy,
} from "@/i18n/cookieConsentCopy";
import { usePathname } from "next/navigation";
import { useInstance } from "@/hooks/useInstance";
import { siteNameOf } from "@/lib/instance/instanceInfo";
import { isAccountPath, isGuestChromePath } from "@/utils/guestChromePath";
import { useCookieConsent } from "@/contexts/CookieConsentContext";

// Any deliberate scroll compacts the banner; 24px ignores rubber-banding and
// the scroll restoration browsers apply on reload.
const COMPACT_SCROLL_THRESHOLD_PX = 24;

/** Accept and Decline look the same and share one row on guest pages. */
const SLIM_BUTTON_CLASS =
  "h-auto min-h-11 min-w-0 flex-1 basis-0 whitespace-normal border-ink-950/40 px-2 py-1.5 font-medium leading-snug text-ink-900 md:min-h-9 md:flex-none md:basis-auto md:px-4";

// Decline-by-default consent banner. Shown only when the visitor has not yet
// made a choice (consent === null) AND after the client hydration read
// (`ready`) so it never flashes onto the SSR HTML.
//
// Copy: diner pages use the 21-locale cookie-consent catalogs (NEW-3) in the
// language of the page; the rest keeps the operator locale. Essential
// cookies are always-on; analytics/marketing are opt-in. The banner stays
// hidden until that copy has loaded.
export function CookieConsent({
  requestLocale,
}: {
  /** The language the server resolved for this request. */
  requestLocale?: string | null;
}) {
  const locale = usePageChromeLocale(requestLocale);
  const siteName = siteNameOf(useInstance().instance);
  const pathname = usePathname();
  const startsCompact = isGuestChromePath(pathname) || isAccountPath(pathname);
  const {
    ready,
    consent,
    accept,
    decline,
    save,
    openerRef,
    bannerSuppressed,
  } = useCookieConsent();
  const dialogRef = useRef<HTMLDivElement>(null);
  const [customizing, setCustomizing] = useState(false);
  const [analytics, setAnalytics] = useState(false);
  const [marketing, setMarketing] = useState(false);
  const [compact, setCompact] = useState(false);
  const [copy, setCopy] = useState<CookieBannerCopy | null>(null);

  useEffect(() => {
    // Keep the previous copy on screen while a new locale loads (cached
    // locales resolve on the next microtask), so navigation never flickers
    // the banner. Only the very first load gates visibility.
    let cancelled = false;
    void loadCookieConsentCopy(locale).then((result) => {
      if (!cancelled) setCopy(result.copy);
    });
    return () => {
      cancelled = true;
    };
  }, [locale]);

  // A modal that owns the bottom of the screen (the guest cart sheet) can ask
  // the banner to step aside while it is open: the banner would otherwise
  // cover its primary action, and a tap on the banner would count as a click
  // outside the modal and close it without recording the choice. The decision
  // is still pending, so the banner returns when the modal closes.
  const bannerVisible =
    ready && consent === null && copy !== null && !bannerSuppressed;
  // Set while the banner is stepping aside for a modal, so it does not pull
  // focus away from the control the modal hands focus back to on close.
  const resumingRef = useRef(false);
  useEffect(() => {
    if (ready && consent === null && bannerSuppressed) {
      resumingRef.current = true;
    } else if (consent !== null) {
      resumingRef.current = false;
    }
  }, [ready, consent, bannerSuppressed]);
  // Compact shortens the disclosure; it never removes the description or the
  // privacy-policy link. Guest and account pages land compact; the rest stays expanded
  // until the visitor scrolls (see the effect below). Customize forces the
  // full copy back open.
  const expanded = !compact || customizing;
  // Guests meet the banner on a phone at the table: one sentence, the policy
  // link and two equal buttons, so the menu under it stays usable.
  const slim = !expanded && isGuestChromePath(pathname);

  // #800 (part 2): reserving page-bottom space fixes bottom-of-page CTAs, but
  // the banner is 328px tall at 390x844 — 39% of the viewport — so mid-page
  // money CTAs are still covered wherever the visitor stops scrolling. Measured
  // at 390x844: scrolling a card to the top of the viewport puts its primary
  // button under the banner. Once the visitor scrolls, shorten the description
  // to one sentence and tighten the policy link (mt-2 -> mt-1). The purpose and
  // the privacy-policy link stay on screen. Compaction is
  // driven by a real scroll event, never by the initial offset, so a restored
  // scroll position still shows the full banner until the visitor moves.
  useEffect(() => {
    if (!bannerVisible) {
      setCompact(startsCompact);
      return;
    }
    // #947 / #863: table home and storefront #menu often never scroll, so
    // compact-on-scroll never fires and the 328px z-[10000] sheet covers
    // Ver Menú / Llamar al mozo and the Pedir FAB. Land compact on guest
    // chrome and on the short account pages; the rest starts expanded until
    // the visitor scrolls.
    if (startsCompact) {
      setCompact(true);
      return;
    }
    const onScroll = () => {
      setCompact((was) => {
        const next = window.scrollY > COMPACT_SCROLL_THRESHOLD_PX;
        return next === was ? was : next;
      });
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, [bannerVisible, startsCompact]);

  // Let marketing layouts reserve bottom space while the banner owns the
  // viewport edge (#34/#53) without importing CookieConsent into every page.
  // #800: publish the measured banner height as --cookie-banner-height so the
  // globals.css rule keyed on data-cookie-banner pads the page bottom by the
  // real banner size — otherwise the fixed banner permanently covers
  // bottom-of-page money CTAs (pricing Start-trial / Talk-to-us) on first
  // visit, since no scroll position ever clears them.
  useEffect(() => {
    const root = document.documentElement;
    if (!bannerVisible) {
      delete root.dataset.cookieBanner;
      root.style.removeProperty("--cookie-banner-height");
      return;
    }
    root.dataset.cookieBanner = "1";
    const setHeight = () => {
      const height = dialogRef.current?.offsetHeight ?? 0;
      root.style.setProperty("--cookie-banner-height", `${height}px`);
    };
    setHeight();
    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver !== "undefined" && dialogRef.current) {
      observer = new ResizeObserver(setHeight);
      observer.observe(dialogRef.current);
    }
    return () => {
      observer?.disconnect();
      delete root.dataset.cookieBanner;
      root.style.removeProperty("--cookie-banner-height");
    };
    // customizing and compaction change the card height; re-measure when they
    // toggle even without ResizeObserver support.
  }, [bannerVisible, customizing, compact]);

  const restoreOpener = useCallback(() => {
    openerRef.current?.focus();
  }, [openerRef]);

  useEffect(() => {
    if (!bannerVisible) return;
    const root = dialogRef.current;
    if (!root) return;
    // Only for someone who reopened it from the footer: on a page load, Enter
    // would otherwise accept analytics cookies.
    const autoFocus = openerRef.current !== null && !resumingRef.current;
    resumingRef.current = false;
    const focusBanner = () => {
      if (!autoFocus || !root.isConnected) return;
      if (root.contains(document.activeElement)) return;
      root.focus();
    };
    // Footer reopen races the opener's click-focus. Immediate + rAF +
    // delayed retries so focus lands inside after the pointer cycle.
    focusBanner();
    const raf = requestAnimationFrame(() => {
      focusBanner();
      requestAnimationFrame(focusBanner);
    });
    const t0 = window.setTimeout(focusBanner, 0);
    const t1 = window.setTimeout(focusBanner, 50);
    const t2 = window.setTimeout(focusBanner, 160);

    // The page behind stays usable, so the banner is not modal: Tab moves on
    // into the page, and Escape only answers the banner from inside it.
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (!root.contains(document.activeElement)) return;
      event.preventDefault();
      decline();
      restoreOpener();
    };
    document.addEventListener("keydown", onKeyDown);
    return () => {
      cancelAnimationFrame(raf);
      window.clearTimeout(t0);
      window.clearTimeout(t1);
      window.clearTimeout(t2);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [bannerVisible, customizing, decline, restoreOpener, openerRef]);

  const t = (key: string): string => {
    if (!copy) return key;
    const map: Record<string, string> = {
      "banner.title": copy.title,
      // The catalogs name the product; the visitor knows the site.
      "banner.description": copy.description.replace("Payverge", () => siteName),
      "banner.shortDescription": copy.shortDescription,
      "banner.acceptAll": copy.acceptAll,
      "banner.declineAll": copy.declineAll,
      "banner.customize": copy.customize,
      "banner.essentialLabel": copy.essentialLabel,
      "banner.essentialDescription": copy.essentialDescription,
      "banner.analyticsLabel": copy.analyticsLabel,
      "banner.analyticsDescription": copy.analyticsDescription,
      "banner.marketingLabel": copy.marketingLabel,
      "banner.marketingDescription": copy.marketingDescription,
      "banner.savePreferences": copy.savePreferences,
      "banner.privacyLink": copy.privacyLink,
      "banner.closeLabel": copy.closeLabel,
      "footer.preferences": copy.preferences,
    };
    return map[key] ?? key;
  };

  // Render nothing on the server / before hydration and once a decision exists.
  if (!bannerVisible) return null;

  return (
    <div
      ref={dialogRef}
      role="dialog"
      data-cookie-consent=""
      tabIndex={-1}
      aria-label={t("banner.title")}
      className={`${
        // The table pages dock their navigation on top of the banner. See-through
        // edges would leave a strip of the page showing between the two.
        /^\/t\//.test(pathname ?? "")
          ? "pointer-events-auto bg-warm-50"
          : "pointer-events-none"
      } outline-none fixed inset-x-0 bottom-0 z-[10000] ${
        slim
          ? "p-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]"
          : "p-4 pb-[max(1.75rem,calc(env(safe-area-inset-bottom)+0.75rem))]"
      } md:p-0 md:pb-0`}
    >
      {/* Phone: padded sheet with Accept and Decline side by side, which wrap
          when a language needs more room. Desktop: flush bottom bar — not a
          centered max-w-3xl card sitting on page or hero CTAs. */}
      <div
        data-testid="cookie-consent-card"
        className={`pointer-events-auto mx-auto flex w-full flex-col rounded-2xl border border-ink-950/10 bg-white ${
          slim ? "px-3 py-2" : "p-4"
        } shadow-[0_10px_40px_rgba(28,25,23,0.18)] md:max-w-none md:flex-row md:items-center md:gap-6 md:rounded-none md:border-x-0 md:border-b-0 md:px-6 md:py-3 md:shadow-[0_-8px_24px_rgba(28,25,23,0.10)] ${
          customizing
            ? "max-h-[calc(100dvh-2rem)] md:max-h-[min(50dvh,28rem)] md:items-start"
            : ""
        }`}
      >
        <div
          className={`min-w-0 flex-1 ${customizing ? "overflow-y-auto" : ""}`}
        >
          {!slim && (
            <h2 className="font-serif text-base text-ink-950 md:text-sm">
              {t("banner.title")}
            </h2>
          )}
          {/* Always rendered (#800). Compact shows one short sentence and
              tightens the policy link; expanded copy is unchanged.
              Customize re-opens the full description. */}
          <p
            data-testid="cookie-consent-description"
            className={`${slim ? "" : "mt-1 "}text-xs leading-snug text-ink-700 md:text-sm md:leading-snug`}
          >
            {t(expanded ? "banner.description" : "banner.shortDescription")}
          </p>
          <div
            className={`${
              slim ? "" : expanded ? "mt-2" : "mt-1"
            } flex flex-wrap items-center gap-x-5`}
          >
            <Link
              href="/privacy-policy"
              className="inline-flex min-h-11 items-center rounded text-xs font-medium text-brand underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand md:min-h-8"
            >
              {t("banner.privacyLink")}
            </Link>
            <button
              type="button"
              aria-expanded={customizing}
              onClick={() => setCustomizing((value) => !value)}
              className="inline-flex min-h-11 items-center rounded text-xs font-medium text-ink-800 underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand md:min-h-8"
            >
              {t("banner.customize")}
            </button>
          </div>

          {/* Category explainer stays collapsed until Customize so the
              default 390 sheet fits without scrolling the actions. */}
          {customizing && (
            <ul className="mt-4 space-y-2 text-xs text-ink-600">
              <li>
                <span className="font-semibold text-ink-800">
                  {t("banner.essentialLabel")}:
                </span>{" "}
                {t("banner.essentialDescription")}
              </li>
              <li>
                <span className="font-semibold text-ink-800">
                  {t("banner.analyticsLabel")}:
                </span>{" "}
                {t("banner.analyticsDescription")}
              </li>
              <li>
                <span className="font-semibold text-ink-800">
                  {t("banner.marketingLabel")}:
                </span>{" "}
                {t("banner.marketingDescription")}
              </li>
            </ul>
          )}

          {customizing && (
            <fieldset className="mt-4 space-y-3 rounded-xl border border-ink-950/10 bg-warm-50 p-4">
              <legend className="px-1 text-sm font-semibold text-ink-900">
                {t("banner.customize")}
              </legend>
              <label className="flex items-center justify-between gap-4 text-sm text-ink-700">
                <span>{t("banner.essentialLabel")}</span>
                <input
                  type="checkbox"
                  checked
                  disabled
                  className="h-4 w-4 accent-brand"
                />
              </label>
              <label className="flex items-center justify-between gap-4 text-sm text-ink-700">
                <span>{t("banner.analyticsLabel")}</span>
                <input
                  type="checkbox"
                  checked={analytics}
                  onChange={(event) => setAnalytics(event.target.checked)}
                  className="h-4 w-4 accent-brand"
                />
              </label>
              <label className="flex items-center justify-between gap-4 text-sm text-ink-700">
                <span>{t("banner.marketingLabel")}</span>
                <input
                  type="checkbox"
                  checked={marketing}
                  onChange={(event) => setMarketing(event.target.checked)}
                  className="h-4 w-4 accent-brand"
                />
              </label>
            </fieldset>
          )}
        </div>

        <div
          data-testid="cookie-consent-actions"
          className={`flex w-full shrink-0 gap-2 ${
            slim ? "" : "mt-1 flex-wrap"
          } md:mt-0 md:w-auto md:flex-nowrap md:items-center`}
        >
          {customizing ? (
            <Button
              radius="lg"
              size="sm"
              onPress={() => {
                save({ analytics, marketing });
                setCustomizing(false);
                restoreOpener();
              }}
              className="h-auto min-h-11 flex-1 whitespace-normal bg-brand py-1.5 font-medium leading-snug text-white md:min-h-9 md:flex-none"
            >
              {t("banner.savePreferences")}
            </Button>
          ) : (
            <Button
              variant={slim ? "bordered" : "solid"}
              radius="lg"
              size="sm"
              onPress={() => {
                setCustomizing(false);
                accept();
                restoreOpener();
              }}
              className={
                slim
                  ? SLIM_BUTTON_CLASS
                  : "h-auto min-h-11 flex-1 whitespace-normal bg-brand py-1.5 font-medium leading-snug text-white md:min-h-9 md:flex-none"
              }
            >
              {t("banner.acceptAll")}
            </Button>
          )}
          <Button
            variant="bordered"
            radius="lg"
            size="sm"
            onPress={() => {
              setCustomizing(false);
              decline();
              restoreOpener();
            }}
            className={
              slim
                ? SLIM_BUTTON_CLASS
                : "h-auto min-h-11 flex-1 whitespace-normal border-ink-950/15 py-1.5 font-medium leading-snug text-ink-800 md:min-h-9 md:flex-none"
            }
          >
            {t("banner.declineAll")}
          </Button>
        </div>
      </div>
    </div>
  );
}
