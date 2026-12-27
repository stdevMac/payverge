/**
 * F4: NextUI Modal hardcodes aria-label="Close" on the visible X button
 * (see @nextui-org/modal getCloseButtonProps). Visually-hidden DismissButtons
 * from @react-aria/overlays use I18nProvider locale instead.
 *
 * Pair this helper's closeButtonProps with NextUIProvider locale (Providers)
 * so both the X button and Dismiss chrome speak the language of the page.
 */
import { closeLabel } from "@/i18n/closeLabelCatalog";

/**
 * BCP-47 tags react-aria ships messages for. It has none for hi, th and vi:
 * there ModalCloseAriaLocalizer also translates the hidden Dismiss buttons.
 */
const REACT_ARIA_LOCALES: Record<string, string> = {
  ar: "ar-AE",
  da: "da-DK",
  de: "de-DE",
  es: "es-ES",
  fr: "fr-FR",
  it: "it-IT",
  ja: "ja-JP",
  ko: "ko-KR",
  nl: "nl-NL",
  no: "nb-NO",
  pl: "pl-PL",
  pt: "pt-BR",
  ru: "ru-RU",
  sv: "sv-SE",
  tr: "tr-TR",
  zh: "zh-CN",
};

/** Map a Payverge locale to the tag that react-aria knows. */
export function toReactAriaLocale(locale: string): string {
  const short = (locale || "en").toLowerCase().split(/[-_]/)[0];
  return REACT_ARIA_LOCALES[short] ?? "en-US";
}

/** Localized aria-label for the visible modal close (X) control. */
export function modalCloseAriaLabel(locale: string): string {
  return closeLabel(locale || "en") ?? "Close";
}

/**
 * Preferred aria-label object for any *hand-rolled* close control.
 * Note: NextUI Modal does **not** accept closeButtonProps — its X button
 * hardcodes "Close". Use ModalCloseAriaLocalizer / LocalizedModal instead.
 */
export function modalCloseButtonProps(locale: string): {
  "aria-label": string;
} {
  return { "aria-label": modalCloseAriaLabel(locale) };
}
