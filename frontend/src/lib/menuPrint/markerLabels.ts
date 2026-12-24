import { loadGuestMessages } from "@/i18n/guestMessages.server";
import {
  normalizeGuestLangParam,
  type StorefrontLocale,
} from "@/i18n/localeRegistry";
import { ALLERGEN_FALLBACK_LABELS } from "@/utils/allergenLabel";

export type MarkerLabels = Readonly<Record<string, string>>;

/** English names, also used for a menu language guests' pages do not cover. */
export const ENGLISH_MARKER_LABELS: MarkerLabels = {
  ...ALLERGEN_FALLBACK_LABELS,
  vegan: "Vegan",
  vegetarian: "Vegetarian",
  "gluten-free": "Gluten-free",
  spicy: "Spicy",
};

export function markerLabelLocale(language: string): StorefrontLocale {
  const tag = language.trim().replaceAll("_", "-");
  return (
    normalizeGuestLangParam(tag) ??
    normalizeGuestLangParam(tag.split("-")[0]) ??
    "en"
  );
}

/** Allergen and dietary names in the menu's language, from the guest texts. */
export async function loadMarkerLabels(
  locale: StorefrontLocale,
): Promise<MarkerLabels> {
  if (locale === "en") return ENGLISH_MARKER_LABELS;
  const { menu } = (await loadGuestMessages(locale)) as {
    menu: {
      allergenNames: Record<string, string>;
      dietaryTagNames: Record<string, string>;
    };
  };
  return {
    ...ENGLISH_MARKER_LABELS,
    ...menu.dietaryTagNames,
    ...menu.allergenNames,
  };
}
