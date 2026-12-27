import {
  getApiErrorCode,
  getApiErrorData,
  getApiErrorMessage,
  getApiErrorStatus,
  isApiNetworkError,
} from "@/utils/apiError";

export interface GuestPaymentErrorInfo {
  code?: string;
  message?: string;
  isNetwork: boolean;
}

export interface GuestPaymentErrorPresentation {
  messageKey: string;
  params?: Record<string, string | number>;
  preserveCart: true;
}

const RATE_LIMITED = "rate_limited";
const USDC_IN_PROGRESS = "usdc_payment_in_progress";

function guestPaymentErrorCode(err: unknown): string | undefined {
  const code = getApiErrorCode(err);
  if (code === "online_checkout_in_progress") {
    const data = getApiErrorData(err) as { params?: { payment?: unknown } };
    return data?.params?.payment === "usdc" ? USDC_IN_PROGRESS : code;
  }
  // Rate limiters answer 429 without a code.
  return code ?? (getApiErrorStatus(err) === 429 ? RATE_LIMITED : undefined);
}

export function guestPaymentErrorInfo(err: unknown): GuestPaymentErrorInfo {
  return {
    code: guestPaymentErrorCode(err),
    message: getApiErrorMessage(err),
    isNetwork: isApiNetworkError(err),
  };
}

const CODE_TO_KEY: Record<string, string> = {
  [RATE_LIMITED]: "payment.errors.rateLimited",
  amount_not_representable: "payment.errors.amountNotRepresentable",
  awaiting_confirmations: "payment.errors.awaitingConfirmations",
  verification_unavailable: "payment.errors.verificationUnavailable",
  payment_failed: "payment.errors.paymentFailed",
  payment_declined: "payment.errors.paymentDeclined",
  insufficient_funds: "payment.errors.insufficientFunds",
  split_share_conflict: "payment.errors.splitShareConflict",
  split_not_open: "payment.errors.splitNotOpen",
  plugin_unavailable: "payment.errors.pluginUnavailable",
  // Staff are about to void or merge the bill (see money-flow.md).
  crypto_payments_paused: "payment.errors.pluginUnavailable",
  // A server administrator suspended or closed the venue.
  business_unavailable: "menu.orderingDisabled",
  crypto_quote_expired: "payment.errors.cryptoQuoteExpired",
  // Guest USDC payer binding: a transfer only settles the quote whose exact
  // amount it carries, mined after that quote was issued.
  amount_mismatch: "payment.errors.cryptoTransferNotForQuote",
  transfer_predates_quote: "payment.errors.cryptoTransferNotForQuote",
  // The transfer is already recorded as a payment (it paid another bill, or
  // this bill under another quote); staff get a tx_hash_conflict alert.
  crypto_tx_already_recorded: "payment.errors.cryptoTransferNotForQuote",
  // A real transfer the backend will not apply by itself; staff were alerted.
  crypto_transfer_review: "paymentProcessor.transferNeedsStaffBody",
  crypto_quote_used: "payment.errors.cryptoQuoteUsed",
  crypto_quote_limit: "payment.errors.generic",
  quote_invalid: "payment.errors.generic",
  auth_failed: "payment.errors.authFailed",
  AUTH_FAILED: "payment.errors.authFailed",
  // Cashier / alternative-payment request path (GUEST-001)
  payment_request_failed: "payment.errors.cashierRequestFailed",
  bill_not_payable: "payment.errors.billNotPayable",
  // The venue rotated its payout wallet mid-payment; refresh the bill.
  settlement_wallet_changed: "payment.errors.billNotPayable",
  // A repeat cashier request while staff already hold one for the balance.
  payment_request_pending: "bill.cashierRequestSentNote",
  // Another guest has an online checkout open; nobody was notified.
  online_checkout_in_progress: "payment.errors.onlineCheckoutInProgress",
  // The same when it is a USDC payment, which holds the bill for longer.
  [USDC_IN_PROGRESS]: "payment.errors.usdcPaymentInProgress",
  idempotency_conflict: "payment.errors.idempotencyConflict",
  // Legacy generic conflict still used by some handlers
  CONFLICT: "payment.errors.billNotPayable",
};

export function presentGuestPaymentError(
  info: GuestPaymentErrorInfo,
): GuestPaymentErrorPresentation {
  const base = { preserveCart: true as const };
  if (info.isNetwork) {
    return { ...base, messageKey: "payment.errors.generic" };
  }
  if (info.code && CODE_TO_KEY[info.code]) {
    return { ...base, messageKey: CODE_TO_KEY[info.code] };
  }
  return { ...base, messageKey: "payment.errors.generic" };
}

// Hold-creation failures carry ONE backend code (split_share_conflict) for
// several distinct races; the sentinel error strings from
// backend/internal/database/bill_split.go are the stable discriminator.
export function presentSplitHoldError(
  info: GuestPaymentErrorInfo,
): GuestPaymentErrorPresentation {
  const base = { preserveCart: true as const };
  if (info.code === "split_share_conflict") {
    const message = (info.message ?? "").toLowerCase();
    if (message.includes("hold has expired")) {
      return { ...base, messageKey: "payment.errors.splitHoldExpired" };
    }
    if (message.includes("exceeds available balance")) {
      return { ...base, messageKey: "payment.errors.splitHoldOverBalance" };
    }
    if (message.includes("fraction is unavailable")) {
      return { ...base, messageKey: "payment.errors.splitHoldItemTaken" };
    }
    return { ...base, messageKey: "payment.errors.splitShareConflict" };
  }
  if (info.code === "split_not_open") {
    return { ...base, messageKey: "payment.errors.splitNotOpen" };
  }
  return { ...base, messageKey: "bill.splitHoldFailed" };
}
