"use client";

import { usePathname } from "next/navigation";
import TopMenuLazy from "@/components/ui/top-menu/TopMenuLazy";
import { Footer } from "@/components/Footer";
import { stripOperatorLocalePrefix } from "@/utils/requestLocale";

// /admin keeps a chrome-less canvas — the global admin console runs
// modal-dense workflows that benefit from the full viewport.
function isChromelessRoute(pathname: string | null): boolean {
  if (!pathname) return false;
  return pathname.startsWith("/admin");
}

// Signed-in dashboard and account routes keep the top nav, but suppress the
// public footer — its links have no place on a portfolio, operator, or
// account surface. Locale switching
// remains available in the relevant dashboard chrome.
function isAuthenticatedChromeRoute(pathname: string | null): boolean {
  if (!pathname) return false;
  return (
    pathname === "/dashboard" ||
    pathname === "/account" ||
    pathname === "/staff/home" ||
    pathname.startsWith("/account/") ||
    hasOwnPhoneHeader(pathname)
  );
}

// On a phone the venue dashboard has its own header (menu button, venue name,
// alerts), so a second bar above it would only repeat the menu icon. Account and
// log out live in that menu.
function hasOwnPhoneHeader(pathname: string | null): boolean {
  return /^\/business\/[^/]+\/dashboard(\/|$)/.test(pathname ?? "");
}

export default function ShellChrome({
  children,
}: {
  children: React.ReactNode;
}) {
  const path = usePathname();
  // "/es-ar/staff/home" is the staff home too.
  const pathname = path && stripOperatorLocalePrefix(path);

  if (isChromelessRoute(pathname)) {
    return <div className="flex-1">{children}</div>;
  }

  const showFooter = !isAuthenticatedChromeRoute(pathname);

  return (
    <>
      <div
        className={hasOwnPhoneHeader(pathname) ? "max-lg:hidden" : "contents"}
      >
        <TopMenuLazy />
      </div>
      <div className="flex-1">{children}</div>
      {showFooter && <Footer />}
    </>
  );
}
