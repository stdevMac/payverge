"use client";

import React from "react";
import { useCookieConsent } from "@/contexts/CookieConsentContext";

/** Reopens the cookie banner, which tells guests to look for this control. */
export default function CookiePreferencesButton({
  t,
  disabled = false,
}: {
  t: (key: string) => string;
  disabled?: boolean;
}) {
  const { reset, setOpener } = useCookieConsent();
  return (
    <button
      type="button"
      disabled={disabled}
      // Keep the opener from winning the click-focus race against the
      // reopened banner, as in components/Footer.tsx (#437).
      onMouseDown={(event) => event.preventDefault()}
      onClick={(event) => {
        setOpener(event.currentTarget);
        reset();
      }}
      className="inline-flex min-h-[24px] items-center rounded text-xs text-ink-700 underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink-700"
    >
      {t("cookies.footer.preferences")}
    </button>
  );
}
