import type { Locale } from "@/i18n/localeRegistry";
import { getTranslation } from "@/i18n/SimpleTranslationProvider";
import {
  getApiErrorCode,
  getApiErrorData,
  getApiErrorStatus,
} from "@/utils/apiError";
import {
  RUNTIME_CONTROL_DISABLED,
  translatedErrorOr,
} from "@/utils/localizedError";

/** Backend codes (server/errors.go) the waiter or the owner can act on. */
const MESSAGE_KEYS: Record<string, string> = {
  mercadopago_reconnect_required: "reconnect",
  mercadopago_permissions_missing: "permissionsMissing",
  mercadopago_rejected: "rejected",
  mercadopago_charge_in_progress: "chargeInProgress",
  mercadopago_amount_too_small: "amountTooSmall",
  mercadopago_balance_changed: "balanceChanged",
  mercadopago_currency_mismatch: "currencyMismatch",
  mercadopago_store_address: "storeAddress",
  online_checkout_in_progress: "guestPayingOnline",
};

/** True when mercadoPagoChargeError has its own message for this failure. */
export function isMercadoPagoChargeErrorCode(code: string | undefined) {
  return Boolean(MESSAGE_KEYS[code ?? ""]);
}

/** What the bill still owes, when it was refused for owing less than charged. */
export function mercadoPagoFreshBalance(err: unknown): number | null {
  const data = getApiErrorData(err) as { balance_cents?: number } | undefined;
  return typeof data?.balance_cents === "number"
    ? data.balance_cents / 100
    : null;
}

/** Translated reason a Point or QR charge failed; never the server's English. */
export function mercadoPagoChargeError(
  err: unknown,
  locale: Locale,
  fallback: string,
): string {
  const code = getApiErrorCode(err);
  const key = MESSAGE_KEYS[code ?? ""];
  if (key) {
    const message = getTranslation(`mercadoPagoPoint.errors.${key}`, locale);
    return typeof message === "string" ? message : fallback;
  }
  // Any other 5xx here is nearly always Mercado Pago itself: say what failed.
  if (
    code !== RUNTIME_CONTROL_DISABLED &&
    (getApiErrorStatus(err) ?? 0) >= 500
  ) {
    return fallback;
  }
  return translatedErrorOr(err, locale, fallback);
}
