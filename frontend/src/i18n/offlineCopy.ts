import type { StorefrontLocale } from "./localeRegistry";

/**
 * Message for a change attempted while offline. The API client shows it outside
 * React, on operator and guest pages alike, so it lives here and not in one of
 * the two provider catalogs. The type keeps the locale list complete.
 */
const COPY: Record<StorefrontLocale, string> = {
  ar: "أنت غير متصل بالإنترنت. لم يتم حفظ أي شيء. حاول مرة أخرى عند عودة الاتصال.",
  da: "Du er offline. Intet blev gemt. Prøv igen, når du har forbindelse.",
  de: "Du bist offline. Es wurde nichts gespeichert. Versuche es erneut, sobald du wieder verbunden bist.",
  en: "You're offline. Nothing was saved. Try again when you're back online.",
  es: "Sin conexión. No se guardó nada. Inténtalo de nuevo cuando vuelva la conexión.",
  "es-AR": "Sin conexión. No se guardó nada. Intentá de nuevo cuando vuelva la conexión.",
  fr: "Vous êtes hors ligne. Rien n'a été enregistré. Réessayez une fois reconnecté.",
  hi: "आप ऑफ़लाइन हैं। कुछ भी सहेजा नहीं गया। कनेक्शन वापस आने पर फिर से कोशिश करें।",
  it: "Sei offline. Non è stato salvato nulla. Riprova quando torna la connessione.",
  ja: "オフラインです。何も保存されていません。接続が戻ってからもう一度お試しください。",
  ko: "오프라인 상태입니다. 아무것도 저장되지 않았습니다. 다시 연결되면 시도해 주세요.",
  nl: "Je bent offline. Er is niets opgeslagen. Probeer het opnieuw zodra je weer verbinding hebt.",
  no: "Du er frakoblet. Ingenting ble lagret. Prøv igjen når du er tilkoblet.",
  pl: "Jesteś offline. Nic nie zostało zapisane. Spróbuj ponownie po odzyskaniu połączenia.",
  pt: "Você está offline. Nada foi salvo. Tente novamente quando a conexão voltar.",
  ru: "Нет подключения к интернету. Ничего не сохранено. Повторите попытку, когда связь восстановится.",
  sv: "Du är offline. Inget sparades. Försök igen när du är ansluten.",
  th: "คุณออฟไลน์อยู่ ไม่มีการบันทึกข้อมูลใดๆ ลองอีกครั้งเมื่อกลับมาออนไลน์",
  tr: "Çevrimdışısınız. Hiçbir şey kaydedilmedi. Bağlantı geri geldiğinde tekrar deneyin.",
  vi: "Bạn đang ngoại tuyến. Chưa có gì được lưu. Hãy thử lại khi có kết nối.",
  zh: "您已离线，未保存任何内容。请在恢复连接后重试。",
};

/** Copy for the language of the page (`<html lang>`, set by both providers). */
export function offlineCopy(): string {
  const lang =
    typeof document === "undefined"
      ? ""
      : document.documentElement.lang.toLowerCase();
  const locales = Object.keys(COPY) as StorefrontLocale[];
  const match =
    locales.find((locale) => locale.toLowerCase() === lang) ??
    locales.find((locale) => locale === lang.split("-")[0]);
  return COPY[match ?? "en"];
}
