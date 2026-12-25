/** Set by the server on orders that ended because their bill was closed. */
export const BILL_CLOSED_REASON = "bill_closed";

/**
 * The kitchen's ready-made reasons, stored in the language of whoever cancelled
 * (kitchen.cancelReasons in the operator messages; a test keeps them in step).
 */
const PRESET_REASON_KEYS: Record<string, string> = {
  "sold out": "orders.cancelReasonSoldOut",
  agotado: "orders.cancelReasonSoldOut",
  "guest changed their mind": "orders.cancelReasonChangedMind",
  "el cliente cambió de idea": "orders.cancelReasonChangedMind",
  mistake: "orders.cancelReasonMistake",
  error: "orders.cancelReasonMistake",
};

/** A ready-made reason in the guest's language; anything typed stays as typed. */
export function guestCancelReason(
  reason: string | null | undefined,
  t: (key: string) => string,
): string {
  const text = (reason ?? "").trim();
  if (text === BILL_CLOSED_REASON) return "";
  const key = PRESET_REASON_KEYS[text.toLowerCase()];
  return key ? t(key) : text;
}
