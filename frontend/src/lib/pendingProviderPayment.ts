import { safeSessionStorage } from "./safeStorage";

const STORAGE_KEY = "payverge_payment";
// After this long a reload shows the bill again instead of the status check.
const RESUME_WINDOW_MS = 30 * 60 * 1000;

/**
 * An online payment the guest left the page for. Only opaque references are
 * stored, no amounts or bill details, to limit XSS exfiltration.
 */
export interface PendingProviderPayment {
  paymentId?: string;
  method?: string;
  billToken?: string;
  splitShareId?: number;
  /**
   * Set once the provider sent the guest back as paid. Without it the guest may
   * have left the provider's page without paying.
   */
  returnedAt?: number;
}

export function readPendingProviderPayment(): PendingProviderPayment | null {
  const raw = safeSessionStorage.getItem(STORAGE_KEY);
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return null;
    const text = (value: unknown) =>
      typeof value === "string" ? value : undefined;
    const positive = (value: unknown) =>
      typeof value === "number" && Number.isFinite(value) && value > 0
        ? value
        : undefined;
    return {
      paymentId: text(parsed.paymentId),
      method: text(parsed.method),
      billToken: text(parsed.billToken) || text(parsed.billNumber),
      splitShareId: positive(parsed.splitShareId),
      returnedAt: positive(parsed.returnedAt),
    };
  } catch (error) {
    console.error("Error parsing stored payment state:", error);
    return null;
  }
}

export function storePendingProviderPayment(
  payment: PendingProviderPayment,
): void {
  safeSessionStorage.setItem(STORAGE_KEY, JSON.stringify(payment));
}

export function clearPendingProviderPayment(): void {
  safeSessionStorage.removeItem(STORAGE_KEY);
}

/** The payment to keep checking when the page of `billToken` is reloaded. */
export function resumableProviderPayment(
  billToken: string,
): { paymentId: string; method: string } | null {
  const stored = readPendingProviderPayment();
  if (!stored?.returnedAt) return null;
  if (Date.now() - stored.returnedAt > RESUME_WINDOW_MS) {
    clearPendingProviderPayment();
    return null;
  }
  if (!stored.paymentId || !stored.method || stored.billToken !== billToken) {
    return null;
  }
  return { paymentId: stored.paymentId, method: stored.method };
}
