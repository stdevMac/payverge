import { headers } from "next/headers";
import { loadGuestMessages } from "./guestMessages.server";
import { defaultLocale, isGuestLocale } from "./localeRegistry";

/** Browser-tab title from the guest messages, in the language of the page. */
export async function guestPageTitle(
  section: string,
  key: string,
): Promise<string> {
  const raw = (await headers()).get("x-payverge-locale") ?? defaultLocale;
  const messages = await loadGuestMessages(
    isGuestLocale(raw) ? raw : defaultLocale,
  );
  const value = (messages[section] as Record<string, unknown> | undefined)?.[
    key
  ];
  return typeof value === "string" ? `${value} | Payverge` : "Payverge";
}
