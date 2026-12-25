const withoutLocale = (pathname: string) =>
  pathname.replace(/^\/(es-ar|es)(?=\/|$)/i, "") || "/";

const ACCOUNT_PATHS = new Set([
  "/dashboard",
  "/business/register",
  "/forgot-password",
  "/reset-password",
  "/verify-email",
]);

/** Short account pages, where a tall cookie banner covers the only button. */
export function isAccountPath(pathname?: string | null): boolean {
  return ACCOUNT_PATHS.has(withoutLocale(pathname ?? ""));
}

/**
 * Guest diner chrome (table QR, storefront, scan) — not marketing/operator.
 * Locale prefixes /es and /es-ar are stripped so /es-ar/t/:code matches.
 */
export function isGuestChromePath(pathname?: string | null): boolean {
  const raw =
    pathname ??
    (typeof window !== "undefined" ? window.location.pathname : "");
  const path = withoutLocale(raw);
  return (
    // Instance root: venue page or venue directory.
    path === "/" ||
    path.startsWith("/t/") ||
    path.startsWith("/b/") ||
    path === "/scan" ||
    path.startsWith("/scan/")
  );
}
