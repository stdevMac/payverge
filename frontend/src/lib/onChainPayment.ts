import type { Payment } from "@/api/bills";

const CRYPTO_METHODS = new Set(["crypto", "cross-chain", "cross_chain"]);

/**
 * A payment settled on chain. The normal refund endpoint answers 409 for these,
 * they go through the crypto refund panel. Card providers also store rows in
 * `payments`, under a `plugin_` transaction reference.
 */
export const isOnChainPayment = (
  payment: Pick<Payment, "payment_method" | "tx_hash">,
): boolean =>
  CRYPTO_METHODS.has((payment.payment_method ?? "").trim()) &&
  !(payment.tx_hash ?? "").startsWith("plugin_");
