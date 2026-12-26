import { useEffect, useState } from "react";
import { normalizeGuestLangParam } from "./localeRegistry";

/**
 * "?lang=…" when this page was opened with a language in its address, else "".
 * A link to another guest page needs it: without the cookie that page would
 * fall back to the language of the venue or the browser.
 */
export function guestLangQuery(): string {
  if (typeof window === "undefined") return "";
  const lang = normalizeGuestLangParam(
    new URLSearchParams(window.location.search).get("lang"),
  );
  return lang ? `?lang=${lang}` : "";
}

/** The same for a link: empty in the first render, as on the server. */
export function useGuestLangQuery(): string {
  const [query, setQuery] = useState("");
  useEffect(() => setQuery(guestLangQuery()), []);
  return query;
}
