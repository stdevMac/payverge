import type { Locale } from "@/i18n/localeRegistry";
import { surfaceBackendError } from "@/utils/localizedError";

/** Map axios/backend errors that carry code period_locked. */
export function isPeriodLockedError(err: unknown): boolean {
  if (!err || typeof err !== "object") return false;
  const e = err as {
    response?: { status?: number; data?: { code?: string; error?: string } };
    code?: string;
  };
  if (e.response?.data?.code === "period_locked") return true;
  if (e.response?.status === 409 && e.response?.data?.code === "period_locked") return true;
  const msg = e.response?.data?.error ?? "";
  return typeof msg === "string" && msg.includes("period is locked");
}

export function periodLockedMessage(
  err: unknown,
  t: (key: string, params?: Record<string, string | number>) => string,
): string {
  const e = err as { response?: { data?: { locked_through?: string; error?: string } } };
  const through = e.response?.data?.locked_through;
  if (through) {
    return t("periodLock.lockedToastThrough", { date: through });
  }
  return t("periodLock.lockedToast");
}

/** Operator copy for a failed ledger action: closed period first, then the server's reason. */
export function accountingActionError(
  err: unknown,
  locale: Locale,
  t: (key: string, params?: Record<string, string | number>) => string,
  fallback: string,
): string {
  return isPeriodLockedError(err)
    ? periodLockedMessage(err, t)
    : surfaceBackendError(err, locale, fallback);
}
