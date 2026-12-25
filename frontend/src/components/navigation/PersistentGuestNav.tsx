"use client";

import React from "react";

import { Menu, Receipt, Home, User, Lock } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useGuestTranslation } from "../../i18n/GuestTranslationProvider";
import { normalizeGuestLocale } from "@/utils/guestCurrencyFormatter";
import { SimpleLanguageSelector } from "../guest/SimpleLanguageSelector";
import { guestBillAmountDue } from "../guest/guestLandingBill";
import { CurrencyPrice } from "../common/CurrencyConverter";
import { useCustomerAuth } from "@/contexts/CustomerAuthContext";
import { countGuestFacingBillItems } from "@/lib/billBundleGrouping";
import { usePublishedHeight } from "@/hooks/usePublishedHeight";

/**
 * Room the guest bottom dock takes at normal text size, with a gap above it.
 * With large text the dock grows, so its measured height is published as CSS
 * var `--guest-nav-height` for landing/menu/bill/profile. Safe-area is NOT
 * included — consumers add `env(safe-area-inset-bottom)` themselves.
 */
export const GUEST_NAV_HEIGHT_PX = 88;
export const GUEST_NAV_CSS_VAR = "--guest-nav-height";
const GUEST_NAV_GAP_PX = 12;

const guestNavRoom = (height: number) =>
  Math.max(GUEST_NAV_HEIGHT_PX, height + GUEST_NAV_GAP_PX);

interface PersistentGuestNavProps {
  tableCode: string;
  currentBill?: {
    bill: {
      total_amount: number;
      paid_amount?: number;
      status?: string;
    };
    items: any[];
  } | null;
  showBackToTable?: boolean;
  isOrderingEnabled?: boolean;
  defaultCurrency?: string;
  displayCurrency?: string;
}

interface TabProps {
  href: string;
  active: boolean;
  icon: React.ReactNode;
  label: React.ReactNode;
  badge?: React.ReactNode;
  tone?: "brand" | "neutral";
  disabled?: boolean;
  onDisabledTap?: () => void;
  /** Read after the badge, which on its own is a bare number. */
  badgeUnit?: string;
}

function Tab({
  href,
  active,
  icon,
  label,
  badge,
  tone = "brand",
  disabled,
  onDisabledTap,
  badgeUnit,
}: TabProps) {
  // Stable width via fixed-min basis. The badge sits above the icon as a chip
  // so the running bill total cannot reflow neighbouring tabs.
  // `min-h-12` (48px) keeps each tab above the 44px iOS HIG tap-target
  // baseline even when the label wraps short. `py-2.5` adds 4px of
  // breathing room over the previous py-2 without changing the icon size.
  const baseClasses =
    "group relative flex flex-1 basis-0 flex-col items-center justify-center gap-1 rounded-2xl px-1 py-2.5 min-h-12 text-center text-[10px] font-semibold uppercase tracking-[0.18em] transition-colors duration-150";
  const stateClasses = disabled
    ? "text-ink-400"
    : active
      ? tone === "brand"
        ? "bg-brand text-white"
        : "bg-ink-900 text-white"
      : "text-ink-500 hover:bg-ink-50 hover:text-ink-900";

  // The badge is painted above the icon but comes last in the DOM, so the link
  // is announced as "Bill $21.53 3 items".
  const content = (
    <>
      <span className="flex h-6 w-6 items-center justify-center">{icon}</span>
      <span className="leading-none">{label}</span>
      {badge && (
        <span className="pointer-events-none absolute -top-2 inline-flex h-4 min-w-[1.25rem] items-center justify-center rounded-full bg-ink-900 px-1.5 text-[10px] font-semibold tabular-nums text-white shadow-sm">
          {" "}
          {badge}
          {badgeUnit && <span className="sr-only"> {badgeUnit}</span>}
        </span>
      )}
    </>
  );

  if (disabled) {
    // A locked tab gets a lock glyph and, when a tap handler is supplied,
    // becomes an interactive button that explains why it's unavailable
    // instead of silently doing nothing.
    const lockedContent = (
      <>
        <span className="pointer-events-none absolute top-0.5 end-0.5 inline-flex h-4 w-4 items-center justify-center rounded-full bg-ink-200 text-ink-600 shadow-sm">
          <Lock className="h-2.5 w-2.5" strokeWidth={2.25} />
        </span>
        {content}
      </>
    );
    if (onDisabledTap) {
      return (
        <button
          type="button"
          onClick={onDisabledTap}
          aria-disabled="true"
          className={`${baseClasses} ${stateClasses} cursor-not-allowed`}
        >
          {lockedContent}
        </button>
      );
    }
    return (
      <div className={`${baseClasses} ${stateClasses}`}>{lockedContent}</div>
    );
  }

  return (
    // No prefetch: each one makes the server look the table up again, and all
    // phones at a table share one budget of reads.
    <Link
      href={href}
      prefetch={false}
      className={`${baseClasses} ${stateClasses}`}
      aria-current={active ? "page" : undefined}
    >
      {content}
    </Link>
  );
}

function PersistentGuestNav({
  tableCode,
  currentBill,
  showBackToTable: _showBackToTable = false,
  isOrderingEnabled = true,
  defaultCurrency = "USD",
  displayCurrency = "USD",
}: PersistentGuestNavProps) {
  const { t, currentLanguage } = useGuestTranslation();
  const moneyLocale = normalizeGuestLocale(currentLanguage);
  const pathname = usePathname();
  const { customerId } = useCustomerAuth();

  const dockRef = usePublishedHeight(GUEST_NAV_CSS_VAR, guestNavRoom);

  const isMenuPage = pathname?.includes("/menu");
  const isBillPage = pathname?.includes("/bill");
  const isProfilePage = pathname?.includes("/profile");
  const isTablePage = !isMenuPage && !isBillPage && !isProfilePage;

  // Defensive: a no-active-bill response can be `{ bill: null }` (H3) if a
  // caller forgets to coerce it to null — never treat that as a live bill.
  const hasBill = Boolean(currentBill?.bill);

  // Guest-facing count: parents only (exclude nested bundle children / discounts)
  // so a handful of Date Night bundles does not badge as 32+ "items".
  const totalItemQuantity = countGuestFacingBillItems(currentBill?.items);

  return (
    <div
      data-testid="persistent-guest-nav"
      className="pointer-events-none fixed bottom-[var(--cookie-banner-height,0px)] left-0 right-0 z-50 border-t border-warm-200 bg-warm-50/85 backdrop-blur-xl"
      style={{
        paddingBottom: "max(env(safe-area-inset-bottom), 0px)",
      }}
    >
      {/* Tabs that no longer fit beside each other, with large text or long
          words, go to a second row instead of off the screen. */}
      <div
        ref={dockRef}
        className="pointer-events-auto mx-auto flex max-w-md flex-wrap items-stretch gap-[4px] px-[8px] py-2 sm:max-w-xl sm:gap-2 sm:px-4 sm:py-3"
      >
        <Tab
          href={`/t/${tableCode}`}
          active={!!isTablePage}
          icon={<Home className="h-5 w-5" strokeWidth={1.75} />}
          label={t("navigation.table")}
        />
        <Tab
          href={`/t/${tableCode}/menu`}
          active={!!isMenuPage}
          icon={<Menu className="h-5 w-5" strokeWidth={1.75} />}
          label={t("navigation.menu")}
        />
        {/* Show the Bill tab whenever the guest has something to pay — even at
            venues where in-app ordering is disabled (the operator can still open
            a bill for the table and the guest pays via QR). Gating this purely on
            isOrderingEnabled stranded pay-only guests with no way to reach their
            bill. The "add an item to start your bill" locked state only makes
            sense when ordering is actually available. */}
        {/* Bill tab: empty bill is still navigable (empty state on /bill).
            Do not lock merely because bill is null — guests should reach the
            empty bill shell. Hidden only when ordering is off AND no bill. */}
        {(isOrderingEnabled || hasBill || !!isBillPage) && (
          <Tab
            href={`/t/${tableCode}/bill`}
            active={!!isBillPage}
            tone="brand"
            icon={<Receipt className="h-5 w-5" strokeWidth={1.75} />}
            label={
              currentBill?.bill ? (
                <span className="font-mono normal-case tracking-normal">
                  <span className="me-1 uppercase tracking-[0.12em]">
                    {t("navigation.bill")}
                  </span>{" "}
                  {/* Show the amount still owed, not the gross total. After a
                      partial payment the gross total contradicts the bill hero
                      (which shows what's left). Money is float64 dollars from
                      JSON — never divide. */}
                  <CurrencyPrice
                    amount={guestBillAmountDue(currentBill.bill)}
                    fromCurrency={defaultCurrency}
                    displayCurrency={displayCurrency}
                    locale={moneyLocale}
                  />
                </span>
              ) : (
                t("navigation.bill")
              )
            }
            badge={
              hasBill && totalItemQuantity > 0 ? totalItemQuantity : undefined
            }
            badgeUnit={t(totalItemQuantity === 1 ? "menu.item" : "menu.items")}
          />
        )}
        {customerId && (
          <Tab
            href={`/t/${tableCode}/profile`}
            active={!!isProfilePage}
            icon={<User className="h-5 w-5" strokeWidth={1.75} />}
            label={t("navigation.profile")}
          />
        )}
        <div className="flex flex-1 basis-0 items-center justify-center">
          <SimpleLanguageSelector tableCode={tableCode} />
        </div>
      </div>
    </div>
  );
}

export default PersistentGuestNav;
