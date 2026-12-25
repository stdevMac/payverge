import { normalizeGuestLangParam, type StorefrontLocale } from "./localeRegistry";

/**
 * The line under each printed table code. Guests read it, so it follows the
 * venue's menu language and not the language of the person who prints. The type
 * keeps the locale list complete.
 */
const CAPTIONS: Record<StorefrontLocale, string> = {
  en: "Scan to view the menu & order",
  es: "Escanea para ver el menú y pedir",
  "es-AR": "Escaneá para ver el menú y pedir",
  pt: "Escaneie para ver o cardápio e pedir",
  ar: "امسح الرمز لعرض القائمة والطلب",
  da: "Scan for at se menuen og bestille",
  de: "Scannen, Speisekarte ansehen und bestellen",
  fr: "Scannez pour voir la carte et commander",
  hi: "मेन्यू देखने और ऑर्डर करने के लिए स्कैन करें",
  it: "Scansiona per vedere il menu e ordinare",
  ja: "スキャンしてメニューを見る・注文する",
  ko: "스캔하여 메뉴를 보고 주문하세요",
  nl: "Scan om het menu te bekijken en te bestellen",
  no: "Skann for å se menyen og bestille",
  pl: "Zeskanuj, aby zobaczyć menu i zamówić",
  ru: "Отсканируйте, чтобы открыть меню и сделать заказ",
  sv: "Skanna för att se menyn och beställa",
  th: "สแกนเพื่อดูเมนูและสั่งอาหาร",
  tr: "Menüyü görmek ve sipariş vermek için okutun",
  vi: "Quét mã để xem thực đơn và gọi món",
  zh: "扫码查看菜单并点餐",
};

/** The caption in the venue's menu language; null while that is not known. */
export function qrSheetCaption(
  menuLanguage: string | null | undefined,
): string | null {
  const locale = normalizeGuestLangParam(menuLanguage);
  return locale && CAPTIONS[locale];
}
