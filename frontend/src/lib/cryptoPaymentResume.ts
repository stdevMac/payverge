/**
 * Persisted double-spend guard for in-flight USDC direct transfers.
 *
 * PaymentProcessor holds the transfer it sent in React state. On a page
 * refresh the component unmounts and that state is lost — dropping the guest
 * to "ready" where a second writeContract would double-spend. We mirror the
 * guard here, one record per bill (guest public_token), in localStorage: a
 * second tab and a browser that was closed and reopened must see it too.
 *
 * quoteToken is bill+amount-bound (low blast radius) and is required by
 * finalizePayment on restore, so it is stored. So are the amounts it was
 * signed for: the tip choice is gone after a reload, and a report with other
 * amounts does not match the quote. No wallet data is persisted.
 *
 * This helper is intentionally generic (not USDC-specific in its shape) so the
 * cross-chain plan can reuse it verbatim for direct USDC and cross-chain flows.
 */

export const CRYPTO_INFLIGHT_KEY = "payverge_crypto_inflight";

/**
 * Housekeeping bound only. A record holds the hash of money that may already
 * have moved, so it must outlive the 30-minute quote: the backend settles a
 * transfer that was mined while its quote was open however late it is
 * reported, and hands any other one to staff. Dropping the record earlier
 * would offer the guest a normal Pay button for a bill they already paid.
 */
const CRYPTO_INFLIGHT_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;

export interface CryptoInflight {
  /** Guest bill capability (public_token) this in-flight transfer belongs to. */
  billToken: string;
  /**
   * The on-chain transfer hash. Re-notifying the same hash is idempotent
   * backend-side. For the cross-chain (LI.FI) flow this is the FINAL Base
   * settlement hash — never a mid-route source-chain hash, which would fail
   * the backend's USDC-on-Base verification.
   */
  txHash: string;
  /** Signed, server-locked USD quote token. finalizePayment needs it on restore. */
  quoteToken: string;
  /** True once the transfer is confirmed on-chain (>=3 confs). */
  confirmed: boolean;
  /**
   * Optional LI.FI route id, echoed back to the backend for traceability on a
   * cross-chain resume. Absent for the direct-USDC flow.
   */
  lifiRouteId?: string;
  /**
   * The source token SYMBOL the first notify recorded (e.g. "WETH"). MUST be
   * persisted and re-sent verbatim on resume: the backend's idempotency match
   * (PaymentMatchesConfirmedInput) compares SourceToken exactly, so a remount
   * that fell back to "UNKNOWN" would 409 against the already-recorded payment.
   * Absent for the direct-USDC flow (no source token to carry).
   */
  sourceToken?: string;
  /**
   * The RESOLVED source-chain name the first notify recorded (e.g. "Base"),
   * already passed through getChainName. Re-sent verbatim on resume for the
   * same exact-match reason as sourceToken; the backend compares SourceChain
   * exactly. Absent for the direct-USDC flow.
   */
  sourceChain?: string;
  /**
   * Optional numeric source chain id (e.g. 8453) backing sourceChain, retained
   * for traceability/debugging on resume. Not directly compared by the backend.
   */
  sourceChainId?: number;
  /** Bill amount the quote was issued for, in dollars, without the tip. */
  amountPaid?: number;
  /** Tip the quote was issued for, in dollars. */
  tipAmount?: number;
  /** Split share the quote was issued for. */
  splitShareId?: number;
  /**
   * Epoch ms when the record was written. Stamped by writeCryptoInflight and
   * used by readCryptoInflight to drop abandoned records.
   * Optional on the input; a stored record without it is treated as expired.
   */
  savedAt?: number;
}

function isCryptoInflight(v: unknown): v is CryptoInflight {
  if (typeof v !== "object" || v === null) return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r.billToken === "string" &&
    typeof r.txHash === "string" &&
    typeof r.quoteToken === "string" &&
    typeof r.confirmed === "boolean"
  );
}

function storageKey(billToken: string): string {
  return `${CRYPTO_INFLIGHT_KEY}:${billToken}`;
}

/** The stored record if it is a usable one of `billToken`. */
function parseCryptoInflight(
  raw: string | null,
  billToken: string,
): CryptoInflight | "expired" | null {
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isCryptoInflight(parsed) || parsed.billToken !== billToken) return null;
    return typeof parsed.savedAt === "number" &&
      Date.now() - parsed.savedAt <= CRYPTO_INFLIGHT_MAX_AGE_MS
      ? parsed
      : "expired";
  } catch {
    return null;
  }
}

/**
 * Up to 1.0.3 the record was kept in sessionStorage under the bare key. A guest
 * who reloads across the upgrade still has a sent transfer there, so move it
 * over. Remove this, and its use in clearCryptoInflight, after one release.
 */
function migrateLegacyCryptoInflight(billToken: string): CryptoInflight | null {
  const record = parseCryptoInflight(
    window.sessionStorage.getItem(CRYPTO_INFLIGHT_KEY),
    billToken,
  );
  if (!record) return null;
  if (record === "expired") {
    window.sessionStorage.removeItem(CRYPTO_INFLIGHT_KEY);
    return null;
  }
  writeCryptoInflight(record);
  // A failed write keeps the old record, the only trace of the transfer.
  if (window.localStorage.getItem(storageKey(billToken))) {
    window.sessionStorage.removeItem(CRYPTO_INFLIGHT_KEY);
  }
  return record;
}

/** Read the in-flight record of `billToken`. */
export function readCryptoInflight(billToken: string): CryptoInflight | null {
  if (typeof window === "undefined") return null;
  try {
    const record = parseCryptoInflight(
      window.localStorage.getItem(storageKey(billToken)),
      billToken,
    );
    if (record === "expired") {
      window.localStorage.removeItem(storageKey(billToken));
    } else if (record) {
      return record;
    }
    return migrateLegacyCryptoInflight(billToken);
  } catch {
    return null;
  }
}

/** Never throws: the transfer is already sent, and the caller must carry on. */
export function writeCryptoInflight(record: CryptoInflight): void {
  if (typeof window === "undefined") return;
  // Stamp savedAt (preserving an explicit one) so reads can enforce the bound.
  const stamped: CryptoInflight = {
    ...record,
    savedAt: record.savedAt ?? Date.now(),
  };
  try {
    window.localStorage.setItem(
      storageKey(record.billToken),
      JSON.stringify(stamped),
    );
  } catch (error) {
    console.error("Could not store the in-flight crypto payment:", error);
  }
}

export function clearCryptoInflight(billToken: string): void {
  if (typeof window === "undefined") return;
  try {
    if (window.localStorage.getItem(storageKey(billToken))) {
      window.localStorage.removeItem(storageKey(billToken));
    } else if (
      parseCryptoInflight(
        window.sessionStorage.getItem(CRYPTO_INFLIGHT_KEY),
        billToken,
      )
    ) {
      window.sessionStorage.removeItem(CRYPTO_INFLIGHT_KEY);
    }
  } catch {
    // Storage is unavailable, so there is nothing to clear.
  }
}

const REFUSED_QUOTES_KEY = "payverge_crypto_refused_quotes";

/**
 * Quotes of a bill whose transfer this guest turned down in their wallet. The
 * backend treats a fresh quote as a payment on its way and holds back loyalty
 * redemptions for it; these are named so the guest does not wait for nothing.
 */
export function readRefusedCryptoQuotes(billToken: string): number[] {
  try {
    const ids: unknown = JSON.parse(
      window.sessionStorage.getItem(`${REFUSED_QUOTES_KEY}:${billToken}`) ?? "[]",
    );
    return Array.isArray(ids) ? ids.filter(Number.isSafeInteger) : [];
  } catch {
    return [];
  }
}

export function rememberRefusedCryptoQuote(billToken: string, quoteId: number): void {
  try {
    window.sessionStorage.setItem(
      `${REFUSED_QUOTES_KEY}:${billToken}`,
      JSON.stringify([...readRefusedCryptoQuotes(billToken), quoteId].slice(-20)),
    );
  } catch {
    // Storage is blocked: the guest waits a few minutes before redeeming.
  }
}

/** True when the guest said no in the wallet, so nothing was sent. */
export function isWalletRejection(err: unknown): boolean {
  for (let cause = err, depth = 0; cause && depth < 5; depth++) {
    const { name, code } = cause as { name?: string; code?: unknown };
    // 4001 is EIP-1193 "user rejected"; wagmi and viem wrap it.
    if (name === "UserRejectedRequestError" || code === 4001) return true;
    cause = (cause as { cause?: unknown }).cause;
  }
  return false;
}
