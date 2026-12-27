"use client";

import { getPublicConfig } from "@/config/publicConfig";
import { getApiErrorStatus, getSafeApiErrorMessage } from "@/utils/apiError";
import {
  guestPaymentErrorInfo,
  presentGuestPaymentError,
} from "@/lib/guestPaymentErrors";

import React, { useState, useEffect, useCallback, useRef } from "react";
import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Progress,
  Spinner,
  Chip,
} from "@nextui-org/react";
import {
  Wallet,
  AlertCircle,
  CheckCircle2,
  ArrowLeft,
  X,
  LogOut,
} from "lucide-react";
import { Hash, createPublicClient, http, type WalletClient } from "viem";
import { getNetwork } from "../../config/network";
import { USDC_ADDRESSES } from "@/constants/usdc";
import {
  CrossChainWalletProvider,
  useCrossChainWallet,
} from "../../lib/lifi/WalletConnectProvider";
import {
  getCryptoQuote,
  reportCryptoQuoteSubmitted,
  updateBillPayment,
} from "../../api/bills";
import {
  readCryptoInflight,
  writeCryptoInflight,
  clearCryptoInflight,
  isWalletRejection,
  type CryptoInflight,
} from "../../lib/cryptoPaymentResume";
import { asDollars } from "@/types/money";
import { isUsableGuestSettlementAddress } from "@/lib/isEvmAddress";
import { formatUsdcMicrounits } from "@/lib/usdcAmount";
import { formatCurrency as formatCurrencyIntl } from "../../api/currency";
import { useInstance } from "@/hooks/useInstance";
import { siteNameOf } from "@/lib/instance/instanceInfo";
import { useGuestTranslation } from "../../i18n/GuestTranslationProvider";

interface PaymentProcessorProps {
  isOpen: boolean;
  onClose: () => void;
  billToken: string;
  totalAmount: number; // Already includes tip
  tipAmount?: number;
  businessName: string;
  businessAddress: string;
  /** Business default currency (ISO 4217); falls back to USD. */
  currency?: string;
  splitShareId?: number;
  onPaymentComplete?: (paymentDetails: {
    totalPaid: number;
    tipAmount: number;
    paymentMethod: string;
    transactionId: string;
  }) => void;
}

/** The sent transfer can no longer be mined, so paying again is safe. */
class TransferFailedError extends Error {}

/**
 * The backend answered and refused to apply the transfer, as opposed to not
 * being reachable or still waiting for the chain. Retrying alone may not help:
 * staff have to look at it.
 */
function isRefusedByBackend(err: unknown): boolean {
  const status = getApiErrorStatus(err);
  return (
    status !== undefined &&
    status >= 400 &&
    status < 500 &&
    ![401, 408, 425, 429].includes(status)
  );
}

type PaymentStep = "connect" | "ready" | "processing" | "success" | "error";

// Inner component that uses the standalone wallet hooks
function PaymentProcessorInner({
  isOpen,
  onClose,
  billToken,
  totalAmount,
  tipAmount = 0,
  businessName,
  businessAddress: _businessAddress,
  currency = "USD",
  splitShareId,
  onPaymentComplete,
}: PaymentProcessorProps) {
  // Footer actions sit where the cookie banner is pinned on a phone; a tap
  // on the banner would also count as a click outside and close the modal.
  useSuppressCookieBanner(isOpen);
  const [paymentStep, setPaymentStep] = useState<PaymentStep>("connect");
  const [error, setError] = useState<string>("");
  const [txHash, setTxHash] = useState<Hash | null>(null);
  // True once the USDC transfer is confirmed on-chain. When set, a retry must
  // ONLY re-send the backend notification — never a second writeContract — so a
  // failed backend notify can't make the guest pay twice.
  const [transferConfirmed, setTransferConfirmed] = useState(false);
  // The backend refused to apply the confirmed transfer; staff must do it.
  const [needsStaff, setNeedsStaff] = useState(false);
  // The transfer this modal sent (or restored). It carries the signed quote and
  // the amounts the quote was issued for; the settlement report must repeat
  // them exactly. While it is set, nothing may start another transfer.
  const attemptRef = useRef<CryptoInflight | null>(null);
  // One wallet or confirmation flow at a time: guards double taps, and keeps a
  // wallet reconnect from resetting the modal under a running flow.
  const busyRef = useRef(false);
  // The quote's exact micro-USDC (base + a unique sub-cent offset that binds
  // the transfer to this quote). Shown while the wallet prompt is open so the
  // guest sees the same figure their wallet asks them to sign.
  const [quotedMicrounits, setQuotedMicrounits] = useState<number | null>(null);
  const { t, currentLanguage } = useGuestTranslation();
  const siteName = siteNameOf(useInstance().instance);

  // Standalone wallet hooks (NOT Dynamic Labs - uses WalletConnect)
  const {
    address,
    isConnected,
    isConnecting,
    connectInjected,
    connectError,
    connectWalletConnect,
    disconnect,
    walletClientOn,
    hasWalletConnect,
  } = useCrossChainWallet();

  const formatCurrency = (value: number) =>
    formatCurrencyIntl(value, currency, undefined, currentLanguage || "en");

  const getProgressValue = () => {
    switch (paymentStep) {
      case "connect":
        return 20;
      case "ready":
        return 50;
      case "processing":
        return 75;
      case "success":
        return 100;
      case "error":
        return 0;
      default:
        return 0;
    }
  };

  const tr = (key: string, fallback: string): string => {
    const v = t(`paymentProcessor.step.${key}`) as string | undefined;
    return v && v !== `paymentProcessor.step.${key}` ? v : fallback;
  };

  const guestText = (key: string, fallback: string): string => {
    const value = t(key) as string | undefined;
    return value && value !== key ? value : fallback;
  };

  const getStepTitle = () => {
    switch (paymentStep) {
      case "connect":
        return tr("connectTitle", "Connect Wallet");
      case "ready":
        return tr("readyTitle", "Confirm Payment");
      case "processing":
        return tr("processingTitle", "Processing Payment");
      case "success":
        return tr("successTitle", "Payment Complete");
      case "error":
        return tr("errorTitle", "Payment Failed");
      default:
        return tr("defaultTitle", "Payment");
    }
  };

  const getStepDescription = () => {
    switch (paymentStep) {
      case "connect":
        return tr("connectBody", "Connect your wallet to pay with USDC");
      case "ready": {
        const body = tr("readyBody", "");
        return body
          ? body
              .replace("{amount}", formatCurrency(totalAmount))
              .replace("{business}", businessName)
          : `Send ${formatCurrency(totalAmount)} to ${businessName}`;
      }
      case "processing":
        return tr("processingBody", "Processing your payment...");
      case "success":
        return tr(
          "successBody",
          "Your payment has been successfully processed",
        );
      case "error":
        return error || tr("errorBody", "Payment failed. Please try again.");
      default:
        return "";
    }
  };

  // Auto-advance when wallet connects
  useEffect(() => {
    if (isConnected && paymentStep === "connect") {
      setPaymentStep("ready");
    }
  }, [isConnected, paymentStep]);

  // Notify the backend of a confirmed on-chain transfer and mark success. This
  // is the only step that should be retried after the transfer confirms — it is
  // idempotent backend-side (Payment.TxHash is uniquely indexed), so re-sending
  // the same hash cannot double-credit or move money again.
  const finalizePayment = useCallback(
    async (record: CryptoInflight) => {
      const tip = record.tipAmount ?? tipAmount;
      const paid = record.amountPaid ?? Math.max(totalAmount - tipAmount, 0);
      // A record with its amounts also says which share it paid, or none.
      const shareId =
        record.amountPaid === undefined ? splitShareId : record.splitShareId;
      setNeedsStaff(false);
      try {
        await updateBillPayment(billToken, {
          transaction_hash: record.txHash,
          amount_paid: asDollars(paid),
          tip_amount: asDollars(tip),
          payment_method: "crypto",
          blockchain_network: getNetwork().name.toLowerCase(),
          quote_token: record.quoteToken,
          ...(shareId ? { split_share_id: shareId } : {}),
        });
      } catch (err: unknown) {
        setNeedsStaff(isRefusedByBackend(err));
        throw err;
      }

      // Backend recorded the payment — the guard has done its job; drop it.
      attemptRef.current = null;
      clearCryptoInflight(billToken);
      onPaymentComplete?.({
        totalPaid: paid + tip,
        tipAmount: tip,
        paymentMethod: "usdc_payment",
        transactionId: record.txHash,
      });
      setPaymentStep("success");
    },
    [billToken, totalAmount, tipAmount, onPaymentComplete, splitShareId],
  );

  const rememberAttempt = useCallback((record: CryptoInflight) => {
    attemptRef.current = record;
    writeCryptoInflight(record);
    setTxHash(record.txHash as Hash);
    setTransferConfirmed(record.confirmed);
  }, []);

  // Wait for the sent transfer and record it. NEVER calls writeContract. The
  // attempt is only given up when the chain says the transfer can no longer
  // happen (reverted, or its nonce was used by another transaction); a timeout
  // or an RPC error proves nothing, so the attempt stays.
  const confirmAndFinalize = useCallback(
    async (sent: CryptoInflight) => {
      let record = sent;
      if (!record.confirmed) {
        const publicClient = createPublicClient({
          chain: getNetwork(),
          transport: http(getPublicConfig().rpcUrl),
        });
        const replacement: { reason?: string } = {};
        const receipt = await publicClient.waitForTransactionReceipt({
          hash: record.txHash as Hash,
          confirmations: 3,
          onReplaced: ({ reason }) => {
            replacement.reason = reason;
          },
        });
        // "repriced" is the same transfer resent with a higher fee: it paid,
        // under a new hash. Any other replacement took the transfer's place.
        const repriced = replacement.reason === "repriced";
        if (receipt.status === "reverted" || (replacement.reason && !repriced)) {
          attemptRef.current = null;
          clearCryptoInflight(billToken);
          setTxHash(null);
          setTransferConfirmed(false);
          throw new TransferFailedError();
        }
        record = {
          ...record,
          txHash: repriced ? receipt.transactionHash : record.txHash,
          confirmed: true,
        };
        rememberAttempt(record);
      }
      await finalizePayment(record);
    },
    [billToken, finalizePayment, rememberAttempt],
  );

  const showPaymentError = useCallback(
    (err: unknown) => {
      const paymentError = guestPaymentErrorInfo(err);
      if (err instanceof TransferFailedError) {
        setError(t("paymentProcessor.transactionReverted") as string);
      } else if (paymentError.code) {
        setError(t(presentGuestPaymentError(paymentError).messageKey) as string);
      } else {
        setError(
          getSafeApiErrorMessage(
            err,
            t("paymentProcessor.paymentFailed") as string,
          ),
        );
      }
      setPaymentStep("error");
    },
    [t],
  );

  // Pick a sent transfer up where it was left: after a reload, on retry, or
  // when another tab already sent one for this bill.
  const resumeAttempt = useCallback(
    async (record: CryptoInflight) => {
      if (busyRef.current) return;
      busyRef.current = true;
      attemptRef.current = record;
      setTxHash(record.txHash as Hash);
      setTransferConfirmed(record.confirmed);
      setError("");
      setPaymentStep("processing");
      try {
        await confirmAndFinalize(record);
      } catch (err: unknown) {
        showPaymentError(err);
      } finally {
        busyRef.current = false;
      }
    },
    [confirmAndFinalize, showPaymentError],
  );

  // Keep the latest resumeAttempt in a ref so the reset-on-open effect can
  // call it WITHOUT depending on its identity. It is recreated every render
  // (it closes over `t`, which GuestTranslationProvider rebuilds each render);
  // listing it as an effect dep would re-run the reset-on-open effect on every
  // render and clobber legitimate state (e.g. an error set by handlePayment, or
  // the rehydrated guard itself).
  const resumeAttemptRef = useRef(resumeAttempt);
  resumeAttemptRef.current = resumeAttempt;

  const openedForRef = useRef<string | null>(null);

  // Reset OR rehydrate state when the modal opens. A page refresh mid-confirm
  // unmounts this component and wipes React state; without rehydration the
  // guest would drop to "ready" and could fire a SECOND writeContract. If a
  // bill-scoped in-flight record survives, restore the guard instead of
  // clearing it.
  useEffect(() => {
    if (!isOpen) {
      openedForRef.current = null;
      return;
    }
    const justOpened = openedForRef.current !== billToken;
    openedForRef.current = billToken;
    if (busyRef.current) return;
    if (!justOpened) {
      // Only the wallet connection changed. Never leave a result, or a sent
      // transfer, for a fresh Pay button.
      setPaymentStep((step) =>
        step === "connect" || step === "ready"
          ? isConnected
            ? "ready"
            : "connect"
          : step,
      );
      return;
    }

    // Storage can be blocked, so fall back to what this mount still knows.
    const known = attemptRef.current;
    const inflight =
      readCryptoInflight(billToken) ??
      (known?.billToken === billToken ? known : null);
    if (inflight) {
      if (inflight.confirmed) {
        // Land on the finalize/retry screen; handleRetry re-notifies the same
        // hash. (renderError keys its confirmed UI off transferConfirmed.)
        attemptRef.current = inflight;
        setError("");
        setTxHash(inflight.txHash as Hash);
        setTransferConfirmed(true);
        setPaymentStep("error");
      } else {
        // Re-enter confirmation for the persisted hash — no wallet call.
        void resumeAttemptRef.current(inflight);
      }
      return;
    }

    attemptRef.current = null;
    setPaymentStep(isConnected ? "ready" : "connect");
    setError("");
    setTxHash(null);
    setTransferConfirmed(false);
    setNeedsStaff(false);
    setQuotedMicrounits(null);
  }, [isOpen, isConnected, billToken]);

  // Handle direct USDC transfer to business
  const handlePayment = useCallback(async () => {
    if (busyRef.current) return;
    // Another tab may have sent a transfer for this bill since this modal
    // opened: follow that one instead of sending a second.
    const sent = attemptRef.current ?? readCryptoInflight(billToken);
    if (sent) {
      await resumeAttempt(sent);
      return;
    }
    if (!isConnected || !address) {
      setError(t("paymentProcessor.walletNotConnected"));
      setPaymentStep("error");
      return;
    }

    busyRef.current = true;
    setPaymentStep("processing");
    setError("");
    setTxHash(null);
    setTransferConfirmed(false);
    setQuotedMicrounits(null);
    let reportedQuote: string | null = null;
    let walletOpened = false;

    try {
      // Get the target network from config
      const targetNetwork = getNetwork();
      const targetNetworkId = targetNetwork.id;

      // Switch the wallet to the settlement network. The guest may refuse, or
      // the wallet may not support it.
      let walletClient: WalletClient;
      try {
        walletClient = await walletClientOn(targetNetworkId);
      } catch (err: unknown) {
        console.error("Wallet network switch failed:", err);
        setError(
          t("paymentProcessor.walletWrongNetwork", {
            network: targetNetwork.name,
          }) as string,
        );
        setPaymentStep("error");
        return;
      }

      // Lock the USD settlement amount server-side (immune to FX drift between
      // quote and transfer). The backend returns the exact USDC micro-units the
      // on-chain transfer must move plus a signed token verifying that amount.
      const amountPaid = Math.max(totalAmount - tipAmount, 0);
      const quote = await getCryptoQuote(billToken, {
        amount_paid: amountPaid,
        tip_amount: tipAmount,
        payment_method: "usdc_payment",
        ...(splitShareId ? { split_share_id: splitShareId } : {}),
      });
      if (
        !quote.quote_token ||
        !Number.isSafeInteger(quote.usd_microunits) ||
        quote.usd_microunits <= 0 ||
        quote.chain_id !== targetNetworkId ||
        quote.token !== "USDC" ||
        !isUsableGuestSettlementAddress(quote.settlement_address)
      ) {
        throw new Error(
          t("paymentProcessor.currencyConversionUnavailable") as string,
        );
      }
      setQuotedMicrounits(quote.usd_microunits);

      // Get USDC contract address based on configured network
      const USDC_ADDRESS = USDC_ADDRESSES[targetNetworkId];
      if (!USDC_ADDRESS) {
        throw new Error(
          t("paymentProcessor.currencyConversionUnavailable") as string,
        );
      }
      // Transfer EXACTLY the locked micro-units (no parseUnits/toFixed
      // rounding). The backend settles only a transfer of exactly this amount:
      // its sub-cent offset is what ties the transfer to this guest's quote,
      // so any other value (even a larger one) is never applied to the bill.
      const amountInWei = BigInt(quote.usd_microunits);

      // Send USDC directly to business address
      if (!walletClient.account) {
        throw new Error(
          (t("paymentProcessor.walletAccountUnavailable") as string) ||
            "Wallet account unavailable. Please reconnect your wallet.",
        );
      }
      // Only an accepted report keeps room on the bill for the transfer, so
      // without one, whatever the reason, the wallet stays closed.
      reportedQuote = quote.quote_token;
      try {
        await reportCryptoQuoteSubmitted(billToken, quote.quote_token);
      } catch (err: unknown) {
        // Without a code there is only English text.
        throw guestPaymentErrorInfo(err).code
          ? err
          : new Error(t("payment.errors.generic") as string);
      }
      walletOpened = true;
      const hash = await walletClient.writeContract({
        address: USDC_ADDRESS as `0x${string}`,
        abi: [
          {
            name: "transfer",
            type: "function",
            inputs: [
              { name: "to", type: "address" },
              { name: "amount", type: "uint256" },
            ],
            outputs: [{ name: "", type: "bool" }],
          },
        ] as const,
        functionName: "transfer",
        args: [quote.settlement_address as `0x${string}`, amountInWei],
        chain: targetNetwork,
        account: walletClient.account,
      });

      // Remember the transfer the instant we have a hash: neither a refresh
      // nor any failure from here on may lead back to a second writeContract.
      const record: CryptoInflight = {
        billToken,
        txHash: hash,
        quoteToken: quote.quote_token,
        confirmed: false,
        amountPaid,
        tipAmount,
        ...(splitShareId ? { splitShareId } : {}),
      };
      rememberAttempt(record);
      await confirmAndFinalize(record);
    } catch (err: unknown) {
      console.error("Payment failed:", err);
      if (reportedQuote && (!walletOpened || isWalletRejection(err))) {
        // Nothing was sent: the bill is free for the others again. The first
        // report may have arrived although its answer did not.
        reportCryptoQuoteSubmitted(billToken, reportedQuote, true).catch(
          () => {},
        );
      }
      showPaymentError(err);
    } finally {
      busyRef.current = false;
    }
  }, [
    isConnected,
    address,
    billToken,
    totalAmount,
    tipAmount,
    walletClientOn,
    resumeAttempt,
    rememberAttempt,
    confirmAndFinalize,
    showPaymentError,
    splitShareId,
    t,
  ]);

  // A transfer was sent and is not known to have failed. Until it is, the only
  // way forward is to check that same transfer again.
  const hasSentTransfer = paymentStep === "error" && txHash !== null;

  // Check if can go back
  const canGoBack = () => {
    return (
      paymentStep === "ready" || (paymentStep === "error" && !hasSentTransfer)
    );
  };

  // Handle going back
  const handleBack = useCallback(() => {
    if (paymentStep === "ready") {
      disconnect();
      setPaymentStep("connect");
    } else if (paymentStep === "error") {
      // Returning to "ready" after a transfer was sent would let the guest pay
      // a second time. Keep them on the check/finalize screen.
      if (hasSentTransfer) return;
      setError("");
      setPaymentStep("ready");
    }
  }, [paymentStep, disconnect, hasSentTransfer]);

  // Handle close
  const handleClose = useCallback(() => {
    if (paymentStep === "processing") {
      return; // Can't close during processing
    }
    onClose();
  }, [paymentStep, onClose]);

  // Handle retry: a sent transfer is only ever checked or reported again. Do
  // NOT restart the wallet flow (that would be a second on-chain payment).
  const handleRetry = useCallback(async () => {
    const sent = attemptRef.current;
    if (sent) {
      await resumeAttempt(sent);
      return;
    }
    setError("");
    setPaymentStep(isConnected ? "ready" : "connect");
  }, [isConnected, resumeAttempt]);

  const connectErrorText = {
    no_wallet: guestText(
      "paymentProcessor.noBrowserWallet",
      "No wallet was found in this browser. Open this page in your wallet app's browser, or choose another payment method.",
    ),
    rejected: guestText(
      "paymentProcessor.walletConnectRejected",
      "The wallet connection was declined. Try again when you are ready.",
    ),
    failed: guestText(
      "paymentProcessor.walletConnectFailed",
      "Could not connect to your wallet. Please try again.",
    ),
  };

  // Render connect step
  const renderConnect = () => (
    <div className="text-center space-y-6">
      <div className="mx-auto w-16 h-16 bg-brand/10 rounded-full flex items-center justify-center">
        <Wallet className="w-8 h-8 text-brand" />
      </div>
      <div className="space-y-2">
        <h3 className="text-lg font-semibold">{getStepTitle()}</h3>
        <p className="text-gray-600">{getStepDescription()}</p>
      </div>
      <div className="bg-gray-50 rounded-lg p-4">
        <div className="flex justify-between font-semibold">
          <span>
            {(t("paymentProcessor.totalAmount") as string) || "Total Amount"}
          </span>
          <span>{formatCurrency(totalAmount)}</span>
        </div>
      </div>

      {/* Wallet connection options */}
      <div className="space-y-3">
        <p className="text-sm font-medium text-gray-700">
          {(t("paymentProcessor.chooseHowToConnect") as string) ||
            "Choose how to connect:"}
        </p>

        <Button
          className="w-full"
          color="primary"
          variant="bordered"
          size="lg"
          isLoading={isConnecting}
          onPress={connectInjected}
          startContent={<Wallet className="w-5 h-5" />}
        >
          {guestText(
            "paymentProcessor.browserWallet",
            "Browser Wallet (MetaMask, etc.)",
          )}
        </Button>

        {connectError && (
          <p
            role="alert"
            className="rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-700"
          >
            {connectErrorText[connectError]}
          </p>
        )}

        {hasWalletConnect && (
          <Button
            className="w-full"
            color="primary"
            size="lg"
            isLoading={isConnecting}
            onPress={connectWalletConnect}
            startContent={
              <svg className="w-5 h-5" viewBox="0 0 24 24" fill="currentColor">
                <path d="M4.913 7.519c3.915-3.831 10.26-3.831 14.174 0l.471.461a.483.483 0 0 1 0 .694l-1.611 1.577a.252.252 0 0 1-.354 0l-.649-.635c-2.73-2.673-7.157-2.673-9.887 0l-.695.68a.252.252 0 0 1-.354 0L4.397 8.72a.483.483 0 0 1 0-.694l.516-.507zm17.506 3.263 1.434 1.404a.483.483 0 0 1 0 .694l-6.466 6.331a.505.505 0 0 1-.708 0l-4.588-4.493a.126.126 0 0 0-.177 0l-4.588 4.493a.505.505 0 0 1-.708 0L.152 12.88a.483.483 0 0 1 0-.694l1.434-1.404a.505.505 0 0 1 .708 0l4.588 4.493a.126.126 0 0 0 .177 0l4.588-4.493a.505.505 0 0 1 .708 0l4.588 4.493a.126.126 0 0 0 .177 0l4.588-4.493a.505.505 0 0 1 .708 0z" />
              </svg>
            }
          >
            {guestText(
              "paymentProcessor.walletConnect",
              "WalletConnect (300+ wallets)",
            )}
          </Button>
        )}

        {/* IMP-08: exit hatch. Don't trap guests who tapped USDC out of
            curiosity but don't have a wallet. Single tap returns to the
            payment-method picker with the bill state preserved. */}
        <Button
          className="w-full mt-2"
          variant="light"
          color="default"
          size="lg"
          onPress={onClose}
          aria-label={
            (t("paymentProcessor.exitToPaymentMethods") as string) ||
            "Use a different payment method"
          }
        >
          ←{" "}
          {(t("paymentProcessor.exitToPaymentMethods") as string) ||
            "Use a different payment method"}
        </Button>

        <p className="text-xs text-gray-500 text-center mt-1">
          {(t("paymentProcessor.noWalletPrimer") as string).replace(
            "Payverge",
            () => siteName,
          ) ||
            "Don't have a wallet? Pay by card or cash instead — no account needed."}
        </p>
      </div>
    </div>
  );

  // Render ready step
  const renderReady = () => (
    <div className="text-center space-y-6">
      <div className="mx-auto w-16 h-16 bg-green-100 rounded-full flex items-center justify-center">
        <CheckCircle2 className="w-8 h-8 text-green-600" />
      </div>
      <div className="space-y-2">
        <h3 className="text-lg font-semibold">{getStepTitle()}</h3>
        <p className="text-gray-600">{getStepDescription()}</p>
      </div>

      {address && (
        <div className="bg-gray-50 rounded-lg p-3">
          <p className="text-xs text-gray-500 mb-1">
            {guestText("paymentProcessor.connectedWallet", "Connected Wallet")}
          </p>
          <p className="text-sm font-mono">
            {address.slice(0, 6)}...{address.slice(-4)}
          </p>
        </div>
      )}

      <div className="bg-gray-50 rounded-lg p-4 space-y-2">
        <div className="flex justify-between">
          <span>{guestText("bill.amountToPay", "Amount")}</span>
          <span className="font-semibold">{formatCurrency(totalAmount)}</span>
        </div>
        <div className="flex justify-between text-sm text-gray-500">
          <span>{guestText("paymentProcessor.to", "To")}</span>
          <span>{businessName}</span>
        </div>
        <div className="flex justify-between text-sm text-gray-500">
          <span>{guestText("paymentProcessor.network", "Network")}</span>
          <span>{getNetwork().name}</span>
        </div>
      </div>

      <Button
        color="primary"
        size="lg"
        className="w-full"
        onPress={handlePayment}
      >
        {/* The figure is the business-currency total — the exact USDC the
            wallet transfers comes from the server quote locked on click, so
            labeling this amount "USDC" was wrong (audit CRIT-3). The USDC
            context lives in the method the guest chose + the Network row. */}
        {guestText("paymentProcessor.payUsdc", "Pay {amount}").replace(
          "{amount}",
          formatCurrency(totalAmount),
        )}
      </Button>

      <Button
        variant="light"
        size="sm"
        color="danger"
        startContent={<LogOut className="w-3 h-3" />}
        onPress={() => {
          disconnect();
          setPaymentStep("connect");
        }}
      >
        {guestText("paymentProcessor.disconnectWallet", "Disconnect Wallet")}
      </Button>
    </div>
  );

  // Render processing step
  const renderProcessing = () => (
    <div className="text-center space-y-6">
      <div className="mx-auto w-16 h-16 bg-brand/10 rounded-full flex items-center justify-center">
        <Spinner size="lg" color="primary" />
      </div>
      <div className="space-y-2">
        <h3 className="text-lg font-semibold">{getStepTitle()}</h3>
        <p className="text-gray-600">{getStepDescription()}</p>
      </div>
      <div className="bg-gray-50 rounded-lg p-4 space-y-2">
        <div className="flex justify-between font-semibold">
          <span>{guestText("bill.amountToPay", "Amount")}</span>
          <span>{formatCurrency(totalAmount)}</span>
        </div>
        {quotedMicrounits !== null && (
          <>
            <div className="flex justify-between gap-4 text-sm">
              <span className="text-gray-600">
                {guestText(
                  "paymentProcessor.exactUsdcAmount",
                  "Exact USDC amount",
                )}
              </span>
              <span
                className="font-mono font-semibold tabular-nums"
                data-testid="exact-usdc-amount"
              >
                {`${formatUsdcMicrounits(quotedMicrounits)} USDC`}
              </span>
            </div>
            <p className="text-xs text-gray-500 text-start">
              {guestText(
                "paymentProcessor.exactUsdcHint",
                "The last digits of this amount link your transfer to this bill.",
              )}
            </p>
          </>
        )}
      </div>
      <p className="text-sm text-gray-500">
        {txHash
          ? guestText(
              "paymentProcessor.checkingTransfer",
              "Checking your transfer on the network. This can take a few minutes. Do not pay again.",
            )
          : guestText(
              "paymentProcessor.confirmInWallet",
              "Please confirm the transaction in your wallet",
            )}
      </p>
    </div>
  );

  // Render success step
  const renderSuccess = () => (
    <div className="text-center space-y-6">
      <div className="mx-auto w-16 h-16 bg-green-100 rounded-full flex items-center justify-center">
        <CheckCircle2 className="w-8 h-8 text-green-600" />
      </div>
      <div className="space-y-2">
        <h3 className="text-lg font-semibold">{getStepTitle()}</h3>
        <p className="text-gray-600">{getStepDescription()}</p>
      </div>
      <div className="bg-gray-50 rounded-lg p-4 space-y-2">
        <div className="flex justify-between font-semibold">
          <span>
            {(t("paymentProcessor.totalPaid") as string) || "Total Paid"}
          </span>
          <span>{formatCurrency(totalAmount)}</span>
        </div>
        <div className="flex justify-between text-sm text-gray-500">
          <span>{(t("paymentProcessor.to") as string) || "To"}</span>
          <span>{businessName}</span>
        </div>
      </div>
      {txHash && (
        <div className="bg-gray-50 rounded-lg p-3">
          <p className="text-xs text-gray-500 mb-1">
            {(t("paymentProcessor.txHash") as string) || "Transaction Hash"}
          </p>
          <a
            href={`${getNetwork().blockExplorers?.default.url}/tx/${txHash}`}
            target="_blank"
            rel="noopener noreferrer"
            className="text-xs font-mono text-brand hover:underline break-all"
          >
            {txHash}
          </a>
        </div>
      )}
    </div>
  );

  // Render error step
  const sentTransferCopy = !hasSentTransfer
    ? null
    : needsStaff
      ? {
          title: guestText(
            "paymentProcessor.transferNeedsStaffTitle",
            "Show this to staff",
          ),
          body: guestText(
            "paymentProcessor.transferNeedsStaffBody",
            "We could not add this transfer to the bill automatically. Show staff the transaction hash below. Do not pay again.",
          ),
        }
      : transferConfirmed
        ? {
            title: guestText(
              "paymentProcessor.transferConfirmedTitle",
              "Payment received — finalizing",
            ),
            body: guestText(
              "paymentProcessor.transferConfirmedBody",
              "Your USDC transfer is confirmed on-chain. We couldn't reach our server to record it. Tap Retry to finish — this will NOT charge you again.",
            ),
          }
        : {
            title: guestText(
              "paymentProcessor.transferUnconfirmedTitle",
              "Transfer not confirmed yet",
            ),
            body: guestText(
              "paymentProcessor.transferUnconfirmedBody",
              "You sent this transfer, but we could not confirm it on the network yet. Do not pay again. Check again in a moment, or show staff the transaction hash.",
            ),
          };

  const renderError = () => (
    <div className="text-center space-y-6">
      <div
        className={`mx-auto w-16 h-16 rounded-full flex items-center justify-center ${
          hasSentTransfer ? "bg-amber-100" : "bg-red-100"
        }`}
      >
        <AlertCircle
          className={`w-8 h-8 ${hasSentTransfer ? "text-amber-600" : "text-red-600"}`}
        />
      </div>
      <div className="space-y-2">
        <h3 className="text-lg font-semibold">
          {sentTransferCopy?.title ?? getStepTitle()}
        </h3>
        <p className="text-gray-600">
          {sentTransferCopy?.body ?? getStepDescription()}
        </p>
      </div>
      {/* Once a transfer was sent, always surface its hash so the guest has
          proof of payment regardless of backend state. */}
      {txHash && (
        <div className="bg-gray-50 rounded-lg p-3">
          <p className="text-xs text-gray-500 mb-1">
            {(t("paymentProcessor.txHash") as string) || "Transaction Hash"}
          </p>
          <a
            href={`${getNetwork().blockExplorers?.default.url}/tx/${txHash}`}
            target="_blank"
            rel="noopener noreferrer"
            className="text-xs font-mono text-brand hover:underline break-all"
          >
            {txHash}
          </a>
        </div>
      )}
      {error && !hasSentTransfer && (
        <div className="bg-red-50 border border-red-200 rounded-lg p-3">
          <p className="text-sm text-red-700">{error}</p>
        </div>
      )}
      <div className="flex gap-3 justify-center">
        {!hasSentTransfer && (
          <Button
            variant="bordered"
            onPress={handleBack}
            startContent={<ArrowLeft className="w-4 h-4 rtl:rotate-180" />}
          >
            {guestText("paymentProcessor.goBack", "Go Back")}
          </Button>
        )}
        <Button color="primary" onPress={handleRetry}>
          {transferConfirmed
            ? guestText("paymentProcessor.retryFinalize", "Retry")
            : hasSentTransfer
              ? guestText("paymentProcessor.checkAgain", "Check Again")
              : guestText("paymentProcessor.tryAgain", "Try Again")}
        </Button>
      </div>

      {/* IMP-08: exit hatch on the error step too. A guest stuck on
          "wrong network" or "insufficient USDC" needs an out — not just
          a Try Again button that'll lead to the same error.
          Hidden once a transfer was sent, so guests are not invited to pay
          again while the first one may still arrive. */}
      {!hasSentTransfer && (
        <Button
          className="w-full mt-2"
          variant="light"
          color="default"
          onPress={onClose}
        >
          ←{" "}
          {(t("paymentProcessor.exitToPaymentMethods") as string) ||
            "Use a different payment method"}
        </Button>
      )}
    </div>
  );

  const renderStepContent = () => {
    switch (paymentStep) {
      case "connect":
        return renderConnect();
      case "ready":
        return renderReady();
      case "processing":
        return renderProcessing();
      case "success":
        return renderSuccess();
      case "error":
        return renderError();
      default:
        return null;
    }
  };

  const shouldShowFooter = () => paymentStep === "success";

  return (
    <Modal
      isOpen={isOpen}
      scrollBehavior="inside"
      onClose={handleClose}
      size="lg"
      isDismissable={paymentStep !== "processing"}
      hideCloseButton={true}
    >
      <ModalContent>
        <ModalHeader className="flex flex-col gap-1">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2">
              {canGoBack() && (
                <Button
                  isIconOnly
                  variant="light"
                  size="sm"
                  onPress={handleBack}
                  aria-label={
                    (t("paymentProcessor.goBackAria") as string) || "Go back"
                  }
                >
                  <ArrowLeft className="w-4 h-4 rtl:rotate-180" />
                </Button>
              )}
              <h2 className="text-xl font-semibold">
                {(t("paymentProcessor.payWithUSDC") as string) ||
                  "Pay with USDC"}
              </h2>
            </div>
            <div className="flex items-center gap-2">
              <Chip size="sm" color="success" variant="flat">
                {getNetwork().name}
              </Chip>
              {paymentStep !== "processing" && (
                <Button
                  isIconOnly
                  variant="light"
                  size="sm"
                  onPress={handleClose}
                  aria-label={
                    (t("paymentProcessor.closeAria") as string) || "Close"
                  }
                >
                  <X className="w-4 h-4" />
                </Button>
              )}
            </div>
          </div>
          <Progress
            value={getProgressValue()}
            className="max-w-md"
            color="primary"
            size="sm"
          />
        </ModalHeader>
        <ModalBody className="pb-6 [&>*]:shrink-0">{renderStepContent()}</ModalBody>
        {shouldShowFooter() && (
          <ModalFooter>
            <Button
              color="primary"
              onPress={onClose}
              className="w-full"
              size="lg"
            >
              {guestText("paymentProcessor.close", "Close")}
            </Button>
          </ModalFooter>
        )}
      </ModalContent>
    </Modal>
  );
}

// Main component that wraps with the standalone wallet provider
export default function PaymentProcessor(props: PaymentProcessorProps) {
  if (!props.isOpen) return null;

  return (
    <CrossChainWalletProvider>
      <PaymentProcessorInner {...props} />
    </CrossChainWalletProvider>
  );
}
