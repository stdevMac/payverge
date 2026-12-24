import { getSiteUrl } from "@/config/publicConfig";

/**
 * The address guests open for a table. Built from the public address, not
 * from the operator's own browser: an owner who sets up the venue through
 * another address would otherwise print codes that only work for them.
 */
export function guestTableUrl(tableCode: string): string {
  return `${getSiteUrl()}/t/${tableCode}`;
}

/** The site address as a person would type it: "venue.example:8080". */
export function readableSiteAddress(siteUrl = getSiteUrl()): string {
  return siteUrl.replace(/^https?:\/\//, "").replace(/\/+$/, "");
}

const PRIVATE_NAME = /(^|\.)(localhost|local|internal|lan|home\.arpa)$/;
const PRIVATE_IPV4 =
  /^(0\.|10\.|127\.|169\.254\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/;
const PRIVATE_IPV6 = /^(::1?$|f[cd][0-9a-f]{2}:|fe[89ab][0-9a-f]:)/;

/**
 * The host, when a guest's phone cannot be expected to reach it (this
 * computer, or a private network). Null when the address looks public.
 */
export function unreachableHost(siteUrl = getSiteUrl()): string | null {
  let host: string;
  try {
    host = new URL(siteUrl).hostname.toLowerCase();
  } catch {
    return null;
  }
  const bare = host.replace(/^\[|\]$/g, "");
  const isPrivate = bare.includes(":")
    ? PRIVATE_IPV6.test(bare)
    : /^[\d.]+$/.test(bare)
      ? PRIVATE_IPV4.test(bare)
      : !bare.includes(".") || PRIVATE_NAME.test(bare);
  return isPrivate ? host : null;
}
