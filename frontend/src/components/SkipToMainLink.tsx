"use client";

import { useEffect, useState } from "react";
import { usePathname } from "next/navigation";
import { getChromeTranslation } from "@/i18n/operatorChromeCatalog";
import {
  chromeCopyLocale,
  isGuestPublicPath,
  useChromeLocale,
} from "@/i18n/useChromeLocale";

/** Locale-aware skip link: guest 21-locale catalog on diner routes only (#519). */
export function SkipToMainLink({
  requestLocale,
  requestLabel,
}: {
  /** The language the server resolved for this request, and the label in it. */
  requestLocale?: string | null;
  requestLabel?: string;
}) {
  const pathname = usePathname();
  const onGuestPage = !!pathname && isGuestPublicPath(pathname);
  const detected = useChromeLocale(onGuestPage ? requestLocale : null);
  const operatorLabel = getChromeTranslation(
    "common.skipToMainContent",
    chromeCopyLocale(detected),
  ) as string;
  const [label, setLabel] = useState(
    (onGuestPage && requestLabel) || operatorLabel,
  );

  useEffect(() => {
    if (typeof window === "undefined" || !isGuestPublicPath(window.location.pathname)) {
      setLabel(operatorLabel);
      return;
    }
    let cancelled = false;
    void import("@/i18n/skipToMainContentCatalog").then((mod) => {
      if (cancelled) return;
      setLabel(mod.skipToMainContentLabel(detected) ?? operatorLabel);
    });
    return () => {
      cancelled = true;
    };
  }, [detected, operatorLabel]);
  return (
    <a
      href="#main-content"
      className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[9999] focus:bg-brand focus:text-white focus:px-4 focus:py-2 focus:rounded-lg focus:text-sm focus:font-medium"
    >
      {label}
    </a>
  );
}
