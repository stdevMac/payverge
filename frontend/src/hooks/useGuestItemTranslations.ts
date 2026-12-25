"use client";

import { useEffect, useState } from "react";
import type { BillItemTranslationMap } from "@/components/guest/billItemTranslation";

type Names = Record<string, Record<string, string>>;

const baseLanguage = (code: string | undefined) =>
  (code ?? "").trim().toLowerCase().split("-")[0];

/**
 * English stands in for a missing translation, as it does on the guest menu:
 * not when the venue writes in English itself, and not when it writes in the
 * guest's own language.
 */
function englishHelps(language: string, venueLanguage: string | undefined): boolean {
  const guest = baseLanguage(language);
  const venue = baseLanguage(venueLanguage);
  return guest !== "en" && venue !== "" && venue !== "en" && guest !== venue;
}

async function loadNames(tableCode: string, language: string): Promise<Names> {
  // The public guest endpoint: these pages have no operator session.
  const { getGuestMenuTranslations } = await import("@/api/currency");
  const data = await getGuestMenuTranslations(tableCode, language);
  const names: Names = { ...(data?.translations?.menu_item ?? {}) };
  for (const [id, value] of Object.entries(data?.translations?.bundle ?? {})) {
    if (!value || typeof value !== "object") continue;
    names[id] = value;
    names[`bundle:${id}`] = value;
  }
  return names;
}

/**
 * Dish names in the guest's language, for resolveBillItemTranslatedName.
 * Nothing is loaded without a language.
 */
export function useGuestItemTranslations(
  tableCode: string,
  language: string | undefined,
  venueLanguage: string | undefined,
): BillItemTranslationMap {
  const [names, setNames] = useState<Names>({});
  useEffect(() => {
    if (!language) {
      setNames({});
      return;
    }
    let cancelled = false;
    // Without a translation the stored names stay. Said out loud so ops can
    // tell a failed read from a missing translation.
    const load = (code: string) =>
      loadNames(tableCode, code).catch((err): Names => {
        console.warn("[guest bill] menu translations unavailable:", err?.message);
        return {};
      });
    void Promise.all([
      load(language),
      englishHelps(language, venueLanguage) ? load("en") : {},
    ]).then(([own, english]) => {
      if (cancelled) return;
      const merged: Names = { ...english };
      for (const [id, value] of Object.entries(own)) {
        if (value?.name?.trim() || !merged[id]) merged[id] = value;
      }
      setNames(merged);
    });
    return () => {
      cancelled = true;
    };
  }, [tableCode, language, venueLanguage]);
  return names;
}
