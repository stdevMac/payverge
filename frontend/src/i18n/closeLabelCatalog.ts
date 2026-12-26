/** Slim 21-locale "Close" catalog. Do not import full guest-messages here: this sits on every route. */
const CLOSE: Record<string, string> = {
  "ar": "إغلاق",
  "da": "Luk",
  "de": "Schließen",
  "en": "Close",
  "es-AR": "Cerrar",
  "es": "Cerrar",
  "fr": "Fermer",
  "hi": "बंद करें",
  "it": "Chiudi",
  "ja": "閉じる",
  "ko": "닫기",
  "nl": "Sluiten",
  "no": "Lukk",
  "pl": "Zamknij",
  "pt": "Fechar",
  "ru": "Закрыть",
  "sv": "Stäng",
  "th": "ปิด",
  "tr": "Kapat",
  "vi": "Đóng",
  "zh": "关闭",
};

/** "Close" in a guest language, or undefined for a language without one. */
export function closeLabel(locale: string): string | undefined {
  return CLOSE[locale] ?? CLOSE[locale.toLowerCase().split(/[-_]/)[0]];
}
