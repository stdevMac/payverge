"use client";

import React, {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  Button,
  Chip,
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  SelectItem,
  useDisclosure,
} from "@nextui-org/react";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import { Banknote, CheckCircle2, Clock } from "lucide-react";
import toast from "react-hot-toast";
import {
  AlternativeBillPayment,
  Payment,
  isActiveBillStatus,
} from "@/api/bills";
import { formatCurrency as formatCurrencyIntl } from "@/api/currency";
import { useBillCapabilities } from "@/hooks/useBillCapabilities";
import { useBusinessAlternativePayments } from "@/hooks/useAlternativePayments";
import { useSSEEvents, type SSEEvent } from "@/hooks/useSSEEvents";
import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { DecimalInput } from "@/components/ui/DecimalInput";
import { operatorBillDisplayNumber } from "@/lib/operatorBillNumber";
import {
  PaymentMethod,
  pendingPaymentToCollect,
  asMoneyString,
  formatUSDCAmount,
  normalizeMoneyInput,
  translatePaymentMethodLabel,
} from "@/types/alternativePayments";
import {
  recordPaymentMethodI18nSuffix,
  recordPaymentTenderOptions,
} from "@/lib/tenderOptions";
import { PanelFailure } from "@/components/ui/AsyncState";
import { MercadoPagoPointCharge } from "@/components/business/payments/MercadoPagoPointCharge";
import { MercadoPagoQRCharge } from "@/components/business/payments/MercadoPagoQRCharge";
import { cashRegisterApi } from "@/api/cashRegister";
import { asDollars } from "@/types/money";
import {
  getApiErrorCode,
  getApiErrorStatus,
  isDefiniteRefusal,
} from "@/utils/apiError";
import { amountForInput } from "@/lib/amountForInput";
import { translatedErrorOr } from "@/utils/localizedError";
import {
  btnPrimaryNextUI,
  btnSecondaryNextUI,
} from "@/components/ui/buttonStyles";
import { OpenCashDrawer } from "./OpenCashDrawer";
import { PriceSuggestion } from "./modals/moneyField";
import { useDiscardGuard } from "./modals/useDiscardGuard";
import { quickCashAmounts, splitCashTender } from "./cashTender";
import {
  alternativePaymentRequestIsExpired,
  formatAlternativePaymentRequestAge,
  formatAlternativePaymentRequestedAt,
} from "@/lib/alternativePaymentExpiry";

const formatMethodLabel = (
  method: string,
  tString: (key: string) => string,
): string => {
  const normalized = method.trim().toLowerCase();
  if (normalized === "crypto") return tString("recordPayment.methods.crypto");
  if (normalized === "cash") return tString("recordPayment.methods.cash");
  if (normalized === "card") return tString("recordPayment.methods.card");
  if (normalized === "venmo") return tString("recordPayment.methods.venmo");
  if (normalized === "other") return tString("recordPayment.methods.other");
  if (!normalized) return tString("recordPayment.methods.unknown");
  return normalized.charAt(0).toUpperCase() + normalized.slice(1);
};

// Translate a PaymentMethod enum label through recordPayment.methods.* so the
// method dropdown + pending rows aren't stuck on the hardcoded English labels
// in PAYMENT_METHOD_OPTIONS (R3-BP-4).
const methodOptionLabel = (
  method: PaymentMethod,
  tString: (key: string) => string,
  locale?: string,
  country?: string | null,
): string => {
  const suffix = recordPaymentMethodI18nSuffix(method, locale, country);
  const translated = tString(`recordPayment.methods.${suffix}`);
  if (translated && translated !== `recordPayment.methods.${suffix}`) {
    return translated;
  }
  return translatePaymentMethodLabel(method, (key) =>
    tString(`recordPayment.methods.${key}`),
  );
};

/** The server refused because the bill changed, without naming a cause. */
const isConflict = (error: unknown): boolean =>
  getApiErrorStatus(error) === 409 &&
  ["", "conflict", "bill_not_payable"].includes(
    (getApiErrorCode(error) ?? "").toLowerCase(),
  );

export interface BillRecordPaymentProps {
  billId: number;
  /** The number staff see on the bill. */
  billNumber: string;
  /** Table, counter or delivery name, shown in the payment form. */
  locationLabel?: string;
  billStatus: string;
  /** Orders waiting for approval whose dishes are not on the bill yet. */
  waitingOrders?: number;
  /** Orders waiting for approval whose dishes this bill already charges. */
  chargedWaitingOrders?: number;
  currency: string;
  remainingAmount: number;
  payments?: Payment[];
  alternativePayments?: AlternativeBillPayment[];
  onPaymentRecorded: () => void;
  tString: (key: string) => string;
  /** Business id for Point / plugin charge flows. */
  businessId?: number | string;
  /** When false, show pending/ledger read-only (host/kitchen). */
  canRecordPayment?: boolean;
  /** Compact layout for display mode side panel */
  compact?: boolean;
  /** Wave 4: parent can pre-open the record modal (BillCreator "Record payment"). */
  autoOpenRecord?: boolean;
  /** Every increase opens the record modal (BillDetailsModal footer). Given,
   *  the button is the parent's and this card shows none of its own (#373). */
  openRequest?: number;
  /** The reserved share this payment is for; null when it is for the bill. */
  share?: { id: number; amount: number; name: string } | null;
  /** How many guest requests wait for "Confirm received". */
  onWaitingRequestsChange?: (count: number) => void;
  /** Request times are shown in the venue's time zone. */
  businessTimezone?: string | null;
  /** Wave 4: print the bill receipt (BillDetailsModal.handlePrintBill). */
  onPrintReceipt?: () => void | Promise<void>;
  /** Fires when the payment window opens and closes. Its last step comes when
   *  the bill is paid, so the parent must keep this mounted until it closes. */
  onSettledStepChange?: (open: boolean) => void;
  /** Whether the viewer may print (print:bill / owner). */
  canPrint?: boolean;
  /** Business address / fiscal country — used to hide US-only tenders. */
  country?: string | null;
}

export const BillRecordPayment: React.FC<BillRecordPaymentProps> = ({
  billId,
  billNumber,
  locationLabel,
  billStatus,
  waitingOrders = 0,
  chargedWaitingOrders = 0,
  currency,
  remainingAmount,
  payments = [],
  alternativePayments = [],
  onPaymentRecorded,
  tString,
  businessId,
  canRecordPayment = true,
  compact = false,
  autoOpenRecord = false,
  openRequest,
  share = null,
  onWaitingRequestsChange,
  businessTimezone = null,
  onPrintReceipt,
  onSettledStepChange,
  canPrint = false,
  country = null,
}) => {
  const { locale } = useSimpleLocale();
  const billIdStr = String(billId);
  const {
    paymentBreakdown,
    pendingPayments,
    loading,
    isRefreshing,
    error: loadError,
    markPayment,
    rejectPayment,
    refresh,
  } = useBusinessAlternativePayments(billIdStr);

  // A guest who asks to pay while this bill is open must show up at once.
  const onLiveEvent = useCallback(
    (event: SSEEvent) => {
      if (
        (event.type === "payment.pending" ||
          event.type === "payment.request.resolved") &&
        Number(event.data.bill_id) === billId
      ) {
        void refresh();
      }
    },
    [billId, refresh],
  );
  useSSEEvents({
    businessId: Number(businessId ?? 0),
    enabled: businessId != null && isActiveBillStatus(billStatus),
    onEvent: onLiveEvent,
    onReconnect: () => void refresh(),
  });

  const { canChargeMercadoPago } = useBillCapabilities();
  const { isOpen, onOpen, onClose } = useDisclosure();
  const [amount, setAmount] = useState("");
  // The balance the form started with, to tell a typed amount from it.
  const [prefilledAmount, setPrefilledAmount] = useState("");
  const [tipAmount, setTipAmount] = useState("");
  const [note, setNote] = useState("");
  const [selectedMethod, setSelectedMethod] = useState<PaymentMethod>(
    PaymentMethod.CASH,
  );
  const [submitting, setSubmitting] = useState(false);
  // Why the payment was refused while guests hold shares of the bill.
  const [heldShares, setHeldShares] = useState<"held" | "payingOnline" | null>(
    null,
  );
  const [confirmingId, setConfirmingId] = useState<string | null>(null);
  const [rejectingId, setRejectingId] = useState<string | null>(null);
  const [settledSuccess, setSettledSuccess] = useState(false);
  // The balance that the payment under way was made for.
  const [submittedDue, setSubmittedDue] = useState<number | null>(null);
  // The recorded payment can be one share of a bill that is still open.
  const [billSettled, setBillSettled] = useState(true);
  const [cashSessionOpen, setCashSessionOpen] = useState<boolean | null>(null);
  const [cashSessionLookupFailed, setCashSessionLookupFailed] = useState(false);
  const [suggestedOpeningFloat, setSuggestedOpeningFloat] = useState(
    asDollars(0),
  );
  // Money to hand back, kept for the "payment complete" step.
  const [settledChange, setSettledChange] = useState(0);
  const [settledTip, setSettledTip] = useState(0);
  // The guest's cash request that waits for a drawer to be opened.
  // The request that guests' held shares leave no room for.
  const [heldForPendingId, setHeldForPendingId] = useState<string | null>(null);
  const [drawerForPendingId, setDrawerForPendingId] = useState<string | null>(
    null,
  );
  // Counts the presses that led here, so each one goes to the question again.
  const [drawerAsked, setDrawerAsked] = useState(0);
  const formId = useId();
  const amountRef = useRef<HTMLInputElement>(null);

  const isPayable = isActiveBillStatus(billStatus);
  const remaining = Math.max(0, remainingAmount);
  // What this payment has to cover. While it is being sent the amount stands
  // still: the live balance already falls when this very payment arrives.
  const liveDue = share ? share.amount : remaining;
  const due = submittedDue ?? liveDue;
  // Nothing is left to pay, and not because of this form.
  const paidByOthers =
    isOpen &&
    !settledSuccess &&
    submittedDue === null &&
    (liveDue <= 0 || !isPayable);
  // Otherwise the bill was voided or its last dish was removed.
  const isPaidBill = billStatus === "paid" || billStatus === "closed";
  const cashSelected = selectedMethod === PaymentMethod.CASH;
  // null = still loading / unverifiable. Cash must stay blocked until an
  // applicable open drawer is confirmed — do not treat unknown as Unassigned.
  const cashSubmitBlocked = cashSelected && cashSessionOpen !== true;
  const cashNeedsSession =
    cashSelected && (cashSessionOpen === false || businessId == null);
  const typedAmount = normalizeMoneyInput(amount, currency, due);
  // Cash only: a guest may hand over more than the balance and get change.
  const cashChange =
    cashSelected && typedAmount !== null
      ? splitCashTender(Number(typedAmount), due).change
      : 0;
  const typedTip = Number(
    tipAmount.trim() ? (normalizeMoneyInput(tipAmount, currency) ?? 0) : 0,
  );
  // "Keep 5" out of the change: the tip is recorded in full either way, so the
  // person at the drawer needs both figures.
  const changeAfterTip = (change: number, tip: number) =>
    change > 0 && tip > 0 ? (
      <span
        className="block text-sm font-normal text-ink-600"
        data-testid="record-payment-change-after-tip"
      >
        {tString("recordPayment.modal.changeAfterTip").replace(
          "{amount}",
          formatCurrency(Math.max(0, Math.round((change - tip) * 100) / 100)),
        )}
      </span>
    ) : null;
  const waitingText = (key: string, count: number) =>
    tString(`recordPayment.${key}.${count === 1 ? "one" : "other"}`).replace(
      "{count}",
      String(count),
    );
  const waitingOrdersNotice =
    isPayable && canRecordPayment && waitingOrders + chargedWaitingOrders > 0 ? (
      <div
        className="mb-3 space-y-1 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-900"
        data-testid="record-payment-waiting-orders"
      >
        {/* Once the bill is paid these can no longer be approved on it. */}
        {waitingOrders > 0 ? (
          <p>{waitingText("waitingOrders", waitingOrders)}</p>
        ) : null}
        {/* The guest pays for these, and the kitchen has not seen them. */}
        {chargedWaitingOrders > 0 ? (
          <p>{waitingText("chargedWaitingOrders", chargedWaitingOrders)}</p>
        ) : null}
      </div>
    ) : null;
  const stillToPay =
    typedAmount !== null
      ? Math.max(
          0,
          Math.round(due * 100) - Math.round(Number(typedAmount) * 100),
        ) / 100
      : 0;
  const amountError =
    amount.trim() === ""
      ? undefined
      : typedAmount === null
        ? tString("recordPayment.errors.amountInvalid")
        : share && Number(typedAmount) < due - 0.001
          ? tString("recordPayment.errors.shareAmount")
          : !cashSelected && Number(typedAmount) > due + 0.001
            ? tString("recordPayment.errors.amountTooHigh")
            : undefined;
  const cashSessionChecking =
    cashSelected &&
    businessId != null &&
    cashSessionOpen === null &&
    !cashSessionLookupFailed;
  // The answer about the drawer changes the height of this form, and the open
  // list of methods closes when its field moves: the notice waits for the list.
  const [methodListOpen, setMethodListOpen] = useState(false);
  useEffect(() => {
    if (!isOpen) setMethodListOpen(false);
  }, [isOpen]);
  const drawerNotice =
    cashSelected && cashSessionLookupFailed
      ? "failed"
      : cashSessionChecking
        ? "checking"
        : cashNeedsSession
          ? "needed"
          : null;
  const shownDrawerNoticeRef = useRef<typeof drawerNotice>(null);
  if (!methodListOpen) shownDrawerNoticeRef.current = drawerNotice;
  const shownDrawerNotice = shownDrawerNoticeRef.current;

  const formatCurrency = useCallback(
    (value: number) => formatCurrencyIntl(value, currency, undefined, locale),
    [currency, locale],
  );

  // Wave 4: parent can pre-open the record modal (BillCreator "Record payment").
  const autoOpenedRef = React.useRef(false);
  useEffect(() => {
    if (
      autoOpenRecord &&
      !autoOpenedRef.current &&
      isPayable &&
      remaining > 0 &&
      canRecordPayment
    ) {
      autoOpenedRef.current = true;
      onOpen();
    }
  }, [autoOpenRecord, isPayable, remaining, canRecordPayment, onOpen]);

  // Starts at the current count, so a remount does not repeat an old request.
  const openRequestRef = React.useRef(openRequest);
  useEffect(() => {
    if (openRequest === undefined || openRequest === openRequestRef.current) {
      return;
    }
    openRequestRef.current = openRequest;
    onOpen();
  }, [openRequest, onOpen]);

  // Prefill only as the modal opens. The balance also changes while it is open
  // (this very payment, or a guest paying by QR), which must not wipe the
  // "payment complete" step or what staff already typed.
  const wasOpenRef = React.useRef(false);
  useEffect(() => {
    const opening = isOpen && !wasOpenRef.current;
    wasOpenRef.current = isOpen;
    if (opening) {
      const balance =
        liveDue > 0 ? amountForInput(liveDue, currency, locale) : "";
      setSubmittedDue(null);
      setAmount(balance);
      setPrefilledAmount(balance);
      setTipAmount("");
      setNote("");
      setSelectedMethod(PaymentMethod.CASH);
      setSettledSuccess(false);
      setSettledChange(0);
      setSettledTip(0);
      setHeldShares(null);
    }
  }, [isOpen, liveDue, currency, locale]);

  // An amount that nobody touched follows the balance.
  useEffect(() => {
    if (!isOpen || submittedDue !== null || liveDue <= 0) return;
    const balance = amountForInput(liveDue, currency, locale);
    if (amount === prefilledAmount && balance !== prefilledAmount) {
      setAmount(balance);
      setPrefilledAmount(balance);
    }
  }, [
    amount,
    currency,
    isOpen,
    liveDue,
    locale,
    prefilledAmount,
    submittedDue,
  ]);

  const { requestClose, prompt: discardPrompt } = useDiscardGuard({
    isOpen,
    isDirty:
      !settledSuccess &&
      !paidByOthers &&
      ((amount.trim() !== "" &&
        amount !== prefilledAmount &&
        typedAmount !==
          normalizeMoneyInput(prefilledAmount, currency, due)) ||
        tipAmount.trim() !== "" ||
        note.trim() !== ""),
    isSaving: submitting,
    onClose,
    title: tString("recordPayment.discard.title"),
    description: tString("recordPayment.discard.description"),
    keepLabel: tString("recordPayment.discard.keep"),
    discardLabel: tString("recordPayment.discard.leave"),
  });

  const waitingRequests = pendingPayments.filter(
    (pending) => !alternativePaymentRequestIsExpired(pending),
  ).length;
  useEffect(() => {
    onWaitingRequestsChange?.(waitingRequests);
    return () => onWaitingRequestsChange?.(0);
  }, [waitingRequests, onWaitingRequestsChange]);

  useEffect(() => {
    onSettledStepChange?.(isOpen);
    return () => onSettledStepChange?.(false);
  }, [isOpen, onSettledStepChange]);

  // Cash recording requires a known open drawer. Unknown (null) stays blocked
  // until GET /current resolves; a lookup failure is an explicit error, not
  // a silent Unassigned-cash path (#374).
  const lookupRef = useRef(0);
  const lookupCashSession = useCallback(async (): Promise<boolean | null> => {
    if (!businessId) return null;
    const lookup = ++lookupRef.current;
    setCashSessionOpen(null);
    setCashSessionLookupFailed(false);
    try {
      const res = await cashRegisterApi.getCurrent(String(businessId));
      if (lookup !== lookupRef.current) return null;
      const open = res.session?.status === "open";
      setSuggestedOpeningFloat(
        asDollars(
          typeof res.suggested_opening_float === "number"
            ? res.suggested_opening_float
            : 0,
        ),
      );
      setCashSessionOpen(open);
      return open;
    } catch {
      if (lookup === lookupRef.current) setCashSessionLookupFailed(true);
      return null;
    }
  }, [businessId]);

  useEffect(() => {
    if (!isOpen) return;
    void lookupCashSession();
    return () => {
      // An answer for a closed form must not decide the next one.
      lookupRef.current += 1;
      setCashSessionOpen(null);
      setCashSessionLookupFailed(false);
    };
  }, [isOpen, lookupCashSession]);

  const ledger = useMemo(() => {
    const cryptoRows = payments
      .filter((p) => p.status === "confirmed" || p.status === "refunded")
      .map((p) => ({
        id: `payment-${p.id}`,
        method: p.payment_method ?? "crypto",
        amount: p.amount,
        tip: p.tip_amount ?? 0,
        at: p.confirmed_at ?? p.created_at,
        refunded: p.status === "refunded",
      }));
    const altRows = alternativePayments
      .filter((p) => p.status === "confirmed" || p.status === "refunded")
      .map((p) => ({
        id: `alt-${p.id}`,
        method: p.payment_method,
        amount: p.amount,
        // tip_amount_cents is CENTS (models_json.go); convert to dollars so it
        // renders with the same "+$X tip" affordance as crypto rows (R3-BP-5).
        tip: (p.tip_amount_cents ?? 0) / 100,
        at: p.confirmed_at ?? p.created_at,
        refunded: p.status === "refunded",
      }));
    return [...cryptoRows, ...altRows].sort((a, b) => {
      const aTime = Date.parse(a.at ?? "") || 0;
      const bTime = Date.parse(b.at ?? "") || 0;
      return bTime - aTime;
    });
  }, [payments, alternativePayments]);

  const handleRecordPayment = async (releaseHeldShares = false) => {
    // Normalize/validate to a 2-decimal string (accepting comma decimals) so
    // the validation gate agrees with the asMoneyString submit path — before,
    // "10,50"/"10.999"/".50" passed parseFloat then threw a generic failure at
    // submit time (R3-BP-6).
    const receivedAmount = normalizeMoneyInput(amount, currency, due);
    if (receivedAmount === null) {
      toast.error(tString("recordPayment.errors.amountInvalid"));
      amountRef.current?.focus();
      return;
    }
    if (share && Number(receivedAmount) < due - 0.001) {
      toast.error(tString("recordPayment.errors.shareAmount"));
      amountRef.current?.focus();
      return;
    }
    if (!cashSelected && Number(receivedAmount) > due + 0.001) {
      toast.error(tString("recordPayment.errors.amountTooHigh"));
      amountRef.current?.focus();
      return;
    }
    // Only the balance is recorded; what is above it goes back as change.
    const { applied, change } = cashSelected
      ? splitCashTender(Number(receivedAmount), due)
      : { applied: Number(receivedAmount), change: 0 };
    const normalizedAmount = applied.toFixed(2);

    let normalizedTip: string | null = null;
    if (tipAmount.trim()) {
      normalizedTip = normalizeMoneyInput(tipAmount, currency);
      if (normalizedTip === null) {
        toast.error(tString("recordPayment.errors.tipInvalid"));
        return;
      }
    }

    if (selectedMethod === PaymentMethod.CASH && cashSessionOpen !== true) {
      toast.error(
        tString(
          cashSessionLookupFailed
            ? "recordPayment.errors.cashSessionLookupFailed"
            : "recordPayment.errors.cashSessionRequired",
        ),
      );
      return;
    }

    // Never the bill's number: this is stored as the name of the person who paid.
    const participantName = note.trim() || share?.name;
    setSubmitting(true);
    setSubmittedDue(due);
    let refused = false;
    try {
      const response = await markPayment(
        undefined,
        asMoneyString(normalizedAmount),
        selectedMethod,
        undefined,
        {
          ...(participantName ? { participantName } : {}),
          ...(share ? { splitShareId: share.id } : {}),
          tipAmount: normalizedTip ? asMoneyString(normalizedTip) : undefined,
          ...(releaseHeldShares ? { releaseHeldShares: true } : {}),
          // No explicit idempotencyKey: the API layer mints an attempt-scoped
          // key and replays it on retry, so a lost response can't double-credit.
        },
      );

      setHeldShares(null);
      refused = !response.success && isDefiniteRefusal(response.error);
      if (response.success) {
        const settles = Number(normalizedAmount) >= remaining - 0.001;
        onPaymentRecorded();
        void refresh();
        if ((settles && onPrintReceipt) || change > 0) {
          // This step is the confirmation; a toast would only cover it.
          setSettledChange(change);
          setSettledTip(Number(normalizedTip ?? 0));
          setBillSettled(settles);
          setSettledSuccess(true);
        } else {
          toast.success(tString("recordPayment.toasts.recorded"));
          onClose();
        }
      } else if (
        share &&
        getApiErrorCode(response.error) === "split_share_conflict"
      ) {
        toast.error(tString("recordPayment.errors.shareGone"));
        onPaymentRecorded();
        onClose();
      } else if (getApiErrorCode(response.error) === "split_share_conflict") {
        setHeldShares("held");
      } else if (
        getApiErrorCode(response.error) === "online_checkout_in_progress"
      ) {
        setHeldShares("payingOnline");
      } else if (
        cashSelected &&
        getApiErrorCode(response.error) === "cash_session_required"
      ) {
        // The drawer was closed meanwhile: the form now offers to open it.
        void lookupCashSession();
      } else if (!refused && getApiErrorStatus(response.error) !== 429) {
        onPaymentRecorded();
        void refresh();
        toast.error(tString("recordPayment.errors.noAnswer"));
      } else {
        // Mostly another payment that came first: get the balance it left.
        onPaymentRecorded();
        void refresh();
        toast.error(
          isConflict(response.error)
            ? tString("recordPayment.errors.changed")
            : translatedErrorOr(
                response.error,
                locale,
                tString("recordPayment.errors.failed"),
              ),
        );
      }
    } catch {
      toast.error(tString("recordPayment.errors.failed"));
    } finally {
      setSubmitting(false);
      // A recorded payment keeps its own figures until the form opens again. So
      // does one without an answer: it may have been recorded, and only the same
      // amount again is recognised as the same payment.
      if (refused) setSubmittedDue(null);
    }
  };

  const handleConfirmPending = async (
    pendingId: string,
    pendingAmount: string,
    afterOpeningDrawer = false,
    releaseHeldShares = false,
  ) => {
    const pending = pendingPayments.find((p) => p.id === pendingId);
    if (pending && alternativePaymentRequestIsExpired(pending)) {
      toast.error(tString("recordPayment.errors.requestExpired"));
      return;
    }
    setConfirmingId(pendingId);
    setHeldForPendingId(null);
    try {
      const dollars = formatUSDCAmount(pendingAmount);
      const response = await markPayment(
        pending?.participantAddress ?? "guest",
        asMoneyString(dollars),
        pending?.paymentMethod ?? PaymentMethod.CASH,
        pendingId,
        releaseHeldShares ? { releaseHeldShares: true } : undefined,
      );

      if (response.success) {
        setDrawerForPendingId(null);
        toast.success(tString("recordPayment.toasts.confirmed"));
        onPaymentRecorded();
        void refresh();
      } else if (
        !afterOpeningDrawer &&
        businessId != null &&
        getApiErrorCode(response.error) === "cash_session_required"
      ) {
        await lookupCashSession(); // for the suggested amount
        setDrawerForPendingId(pendingId);
        setDrawerAsked((asked) => asked + 1);
      } else if (getApiErrorCode(response.error) === "split_share_conflict") {
        setHeldForPendingId(pendingId);
      } else {
        toast.error(
          getApiErrorCode(response.error) === "online_checkout_in_progress"
            ? tString("recordPayment.heldShares.payingOnline")
            : translatedErrorOr(
                response.error,
                locale,
                tString("recordPayment.errors.failed"),
              ),
        );
      }
    } catch {
      toast.error(tString("recordPayment.errors.failed"));
    } finally {
      setConfirmingId(null);
    }
  };

  const handleRejectPending = async (pendingId: string) => {
    setRejectingId(pendingId);
    try {
      const response = await rejectPayment(pendingId);
      if (response.success) {
        toast.success(tString("recordPayment.toasts.rejected"));
        onPaymentRecorded();
        void refresh();
      } else {
        toast.error(tString("recordPayment.errors.rejectFailed"));
      }
    } catch {
      toast.error(tString("recordPayment.errors.rejectFailed"));
    } finally {
      setRejectingId(null);
    }
  };

  const hasPayments = ledger.some((row) => !row.refunded);

  if (
    !isPayable &&
    !isOpen &&
    ledger.length === 0 &&
    pendingPayments.length === 0
  ) {
    return null;
  }

  return (
    <section
      className={`rounded-2xl border border-warm-200/80 bg-white/90 shadow-sm shadow-warm-900/5 ${
        compact ? "p-3" : "p-4"
      }`}
      aria-label={tString("recordPayment.title")}
    >
      <div className="mb-3 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold uppercase tracking-wider text-ink-950">
            {tString("recordPayment.title")}
          </h3>
          <p className="mt-1 text-sm text-ink-600">
            {isPayable && canRecordPayment
              ? tString("recordPayment.subtitlePayable").replace(
                  "{remaining}",
                  formatCurrency(remaining),
                )
              : isPayable && !canRecordPayment
                ? tString("recordPayment.subtitleReadOnly")
                : tString("recordPayment.subtitleSettled")}
          </p>
        </div>
        {isPayable && remaining > 0 && canRecordPayment ? (
          <div className="flex flex-wrap items-center gap-2">
            {openRequest === undefined ? (
              <Button
                color="primary"
                className="rounded-xl font-semibold"
                startContent={<Banknote className="h-4 w-4" />}
                onPress={onOpen}
                data-testid="bill-record-payment-open"
              >
                {tString("recordPayment.actions.record")}
              </Button>
            ) : null}
            {businessId != null ? (
              <>
                <MercadoPagoPointCharge
                  businessId={businessId}
                  billId={billId}
                  remainingAmount={remaining}
                  currency={currency}
                  canCharge={canRecordPayment && canChargeMercadoPago}
                  onPaymentSettled={onPaymentRecorded}
                  compact={compact}
                />
                <MercadoPagoQRCharge
                  businessId={businessId}
                  billId={billId}
                  remainingAmount={remaining}
                  currency={currency}
                  canCharge={canRecordPayment && canChargeMercadoPago}
                  onPaymentSettled={onPaymentRecorded}
                  compact={compact}
                />
              </>
            ) : null}
          </div>
        ) : null}
      </div>

      {waitingOrdersNotice}

      {loadError && !paymentBreakdown ? (
        <PanelFailure
          className="mb-4"
          title={tString("recordPayment.loadError.title")}
          message={tString("recordPayment.loadError.message")}
          retryLabel={tString("recordPayment.loadError.retry")}
          onRetry={refresh}
          isRetrying={isRefreshing}
        />
      ) : null}

      {pendingPayments.length > 0 ? (
        <div className="mb-4 space-y-2">
          <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wide text-amber-800">
            <Clock className="h-3.5 w-3.5" />
            {tString("recordPayment.pending.title")}
          </div>
          {pendingPayments.map((pending) => {
            const { total, tip } = pendingPaymentToCollect(pending);
            const expired = alternativePaymentRequestIsExpired(pending);
            const requestedAt = formatAlternativePaymentRequestedAt(
              pending.timestamp,
              locale,
              businessTimezone,
            );
            const age = formatAlternativePaymentRequestAge(pending.timestamp);
            return (
              <div
                key={pending.id}
                className={`flex flex-wrap items-center justify-between gap-2 rounded-xl border px-3 py-2 ${
                  expired
                    ? "border-rose-200 bg-rose-50"
                    : "border-amber-200 bg-amber-50"
                }`}
              >
                <div className="min-w-0">
                  <p className="text-sm font-medium text-ink-900">
                    {methodOptionLabel(
                      pending.paymentMethod,
                      tString,
                      locale,
                      country,
                    )}{" "}
                    · {formatCurrency(total)}
                  </p>
                  {tip > 0 ? (
                    <p
                      className="text-xs font-medium text-ink-700"
                      data-testid="pending-payment-tip"
                    >
                      {tString("recordPayment.pending.includesTip").replace(
                        "{tip}",
                        formatCurrency(tip),
                      )}
                    </p>
                  ) : null}
                  <p className="truncate text-xs text-ink-600">
                    {pending.participantName?.trim() ||
                      // Anything but a wallet is our own reference.
                      (/^0x[0-9a-f]{40}$/i.test(pending.participantAddress ?? "")
                        ? pending.participantAddress
                        : "") ||
                      tString("recordPayment.pending.guest")}
                  </p>
                  <p className="mt-1 text-xs text-ink-500">
                    <span data-testid="pending-payment-requested-at">
                      {tString("recordPayment.pending.requestedAt").replace(
                        "{time}",
                        requestedAt,
                      )}
                    </span>
                    {" · "}
                    <span data-testid="pending-payment-age">{age}</span>
                  </p>
                  {expired ? (
                    <p
                      className="mt-1 text-xs font-semibold text-rose-700"
                      data-testid="pending-payment-expired"
                    >
                      {tString("recordPayment.pending.expired")}
                    </p>
                  ) : null}
                </div>
                {canRecordPayment && isPayable ? (
                  <div className="flex items-center gap-2">
                    <Button
                      variant="flat"
                      className="min-h-11 rounded-lg font-semibold text-rose-700"
                      isLoading={rejectingId === pending.id}
                      isDisabled={
                        confirmingId !== null ||
                        (rejectingId !== null && rejectingId !== pending.id)
                      }
                      onPress={() => handleRejectPending(pending.id)}
                    >
                      {tString("recordPayment.pending.reject")}
                    </Button>
                    <Button
                      color="primary"
                      className="min-h-11 rounded-lg font-semibold"
                      isLoading={confirmingId === pending.id}
                      isDisabled={
                        expired ||
                        rejectingId !== null ||
                        (confirmingId !== null && confirmingId !== pending.id)
                      }
                      onPress={() =>
                        handleConfirmPending(pending.id, pending.amount)
                      }
                    >
                      {tString("recordPayment.pending.confirm")}
                    </Button>
                  </div>
                ) : !isPayable ? null : (
                  <Chip
                    size="sm"
                    variant="flat"
                    className="bg-amber-100 text-amber-800"
                  >
                    {tString("recordPayment.pending.awaitingStaff")}
                  </Chip>
                )}
                {heldForPendingId === pending.id ? (
                  <div role="alert" className="w-full text-sm text-amber-900">
                    <p>{tString("recordPayment.heldShares.held")}</p>
                    <Button
                      radius="full"
                      variant="bordered"
                      className={`mt-2 h-auto min-h-11 whitespace-normal py-2 ${btnSecondaryNextUI}`}
                      onPress={() =>
                        void handleConfirmPending(
                          pending.id,
                          pending.amount,
                          false,
                          true,
                        )
                      }
                    >
                      {tString("recordPayment.heldShares.release")}
                    </Button>
                  </div>
                ) : null}
                {drawerForPendingId === pending.id && businessId != null ? (
                  <div className="w-full">
                    <OpenCashDrawer
                      focusRequest={drawerAsked}
                      businessId={businessId}
                      currency={currency}
                      suggestedFloat={suggestedOpeningFloat}
                      message={tString(
                        "recordPayment.warnings.cashSessionRequired",
                      )}
                      tString={tString}
                      onOpened={() => {
                        setDrawerForPendingId(null);
                        void handleConfirmPending(
                          pending.id,
                          pending.amount,
                          true,
                        );
                      }}
                    />
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      ) : null}

      {ledger.length > 0 ? (
        <div className="space-y-2">
          <p className="text-xs font-semibold uppercase tracking-wide text-ink-500">
            {tString("recordPayment.ledger.title")}
          </p>
          <ul className="space-y-1.5">
            {ledger.map((row) => (
              <li
                key={row.id}
                className="flex items-center justify-between gap-2 rounded-lg bg-warm-50 px-3 py-2 text-sm"
              >
                <span className="text-ink-700">
                  {formatMethodLabel(row.method, tString)}
                  {row.refunded ? (
                    <span className="ml-2 text-xs font-semibold text-ink-600">
                      {tString("recordPayment.ledger.refunded")}
                    </span>
                  ) : null}
                </span>
                <span
                  className={`font-mono font-semibold tabular-nums ${
                    row.refunded ? "text-ink-500 line-through" : "text-ink-900"
                  }`}
                >
                  {formatCurrency(row.amount)}
                  {row.tip > 0 ? (
                    <span className="ml-1 text-xs font-normal text-emerald-700">
                      +{formatCurrency(row.tip)}{" "}
                      {tString("recordPayment.ledger.tip")}
                    </span>
                  ) : null}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : !loading && isPayable && remaining > 0 ? (
        <p className="text-sm text-ink-500">{tString("recordPayment.empty")}</p>
      ) : null}

      {isPayable && remaining <= 0 && hasPayments ? (
        <Chip
          size="sm"
          variant="flat"
          className="mt-3 bg-emerald-50 font-medium text-emerald-700"
          startContent={<CheckCircle2 className="h-3.5 w-3.5" />}
        >
          {tString("recordPayment.status.paid")}
        </Chip>
      ) : null}

      <Modal
        scrollBehavior="inside"
        isOpen={isOpen}
        onClose={requestClose}
        size="md"
        // Clear of the toasts at the top and the payment card at the bottom.
        placement={settledSuccess || paidByOthers ? "center" : "auto"}
        isDismissable={!submitting}
        isKeyboardDismissDisabled={submitting}
      >
        <ModalContent>
          <ModalHeader className="flex flex-col gap-1 border-b border-warm-200">
            {tString("recordPayment.modal.title")}
            <span
              className="text-sm font-normal text-ink-600"
              data-testid="record-payment-bill"
            >
              {`${tString("billNumber")} #${billNumber}`}
              {locationLabel ? ` · ${locationLabel}` : ""}
            </span>
          </ModalHeader>
          <ModalBody className="gap-4 py-5">
            {settledSuccess ? (
              <div
                data-testid="record-payment-settled"
                className="flex flex-col items-center gap-4 py-4 text-center"
              >
                <CheckCircle2
                  className="h-10 w-10 text-emerald-600"
                  aria-hidden="true"
                />
                <p className="text-sm font-semibold text-ink-900" role="status">
                  {tString(
                    billSettled
                      ? "recordPayment.settled.title"
                      : "recordPayment.toasts.recorded",
                  )}
                </p>
                {settledChange > 0 ? (
                  <p
                    className="text-2xl font-semibold tabular-nums text-ink-950"
                    data-testid="record-payment-settled-change"
                  >
                    {tString("recordPayment.modal.change").replace(
                      "{amount}",
                      formatCurrency(settledChange),
                    )}
                    {changeAfterTip(settledChange, settledTip)}
                  </p>
                ) : null}
                <div className="flex flex-wrap justify-center gap-2">
                  {canPrint && onPrintReceipt ? (
                    <Button
                      radius="full"
                      className={`min-h-11 ${btnPrimaryNextUI}`}
                      onPress={() => {
                        void onPrintReceipt();
                      }}
                    >
                      {tString("recordPayment.settled.print")}
                    </Button>
                  ) : null}
                  <Button
                    variant={canPrint && onPrintReceipt ? "light" : "solid"}
                    radius="full"
                    className={`min-h-11 ${
                      canPrint && onPrintReceipt ? "" : btnPrimaryNextUI
                    }`}
                    onPress={() => {
                      setSettledSuccess(false);
                      onClose();
                    }}
                  >
                    {tString("recordPayment.settled.done")}
                  </Button>
                </div>
              </div>
            ) : paidByOthers ? (
              <div
                data-testid="record-payment-paid-by-others"
                className="flex flex-col items-center gap-4 py-4 text-center"
              >
                <CheckCircle2
                  className="h-10 w-10 text-emerald-600"
                  aria-hidden="true"
                />
                <p className="text-sm font-semibold text-ink-900" role="status">
                  {tString(
                    isPaidBill
                      ? "recordPayment.paidByOthers.title"
                      : "recordPayment.paidByOthers.nothingLeftTitle",
                  )}
                </p>
                <p className="text-sm text-ink-600">
                  {tString(
                    isPaidBill
                      ? "recordPayment.paidByOthers.hint"
                      : "recordPayment.paidByOthers.nothingLeftHint",
                  )}
                </p>
                <Button
                  radius="full"
                  className={`min-h-11 ${btnPrimaryNextUI}`}
                  onPress={onClose}
                >
                  {tString("recordPayment.paidByOthers.close")}
                </Button>
              </div>
            ) : (
              <form
                id={formId}
                // Our own messages and focus handle invalid amounts.
                noValidate
                className="flex flex-col gap-4"
                onSubmit={(event) => {
                  event.preventDefault();
                  event.stopPropagation();
                  if (!submitting && !cashSubmitBlocked) {
                    void handleRecordPayment();
                  }
                }}
              >
                <p className="text-sm text-ink-600">
                  {share
                    ? tString("recordPayment.modal.shareDescription")
                        .replace("{name}", share.name)
                        .replace("{amount}", formatCurrency(due))
                    : tString("recordPayment.modal.description").replace(
                        "{remaining}",
                        formatCurrency(due),
                      )}
                </p>
                {waitingOrdersNotice}

                <DecimalInput
                  ref={amountRef}
                  label={tString(
                    cashSelected
                      ? "recordPayment.modal.cashReceived"
                      : "recordPayment.modal.amount",
                  )}
                  min={0}
                  step={0.01}
                  maxFractionDigits={2}
                  currency={currency}
                  value={amount}
                  onValueChange={setAmount}
                  isInvalid={amountError !== undefined}
                  errorMessage={amountError}
                  startContent={
                    <span className="text-sm text-ink-500">
                      {formatCurrencyIntl(0, currency)
                        .replace(/[\d.,\s]/g, "")
                        .trim() || "$"}
                    </span>
                  }
                  data-testid="record-payment-amount"
                />
                <PriceSuggestion
                  value={amount}
                  currency={currency}
                  onAccept={setAmount}
                />

                {cashSelected ? (
                  <>
                    <div
                      role="group"
                      aria-label={tString("recordPayment.modal.quickAmounts")}
                      className="flex flex-wrap gap-2"
                    >
                      {quickCashAmounts(due, currency).map((quick) => (
                        <Button
                          key={quick}
                          radius="full"
                          variant="bordered"
                          className={`min-h-11 tabular-nums ${btnSecondaryNextUI}`}
                          onPress={() =>
                            setAmount(
                              amountForInput(quick, currency, locale),
                            )
                          }
                        >
                          {formatCurrency(quick)}
                        </Button>
                      ))}
                    </div>
                  </>
                ) : null}
                {cashSelected || stillToPay > 0 ? (
                  <p
                    role="status"
                    className="text-lg font-semibold tabular-nums text-ink-950 empty:hidden"
                    data-testid="record-payment-change"
                  >
                    {cashChange > 0
                      ? tString("recordPayment.modal.change").replace(
                          "{amount}",
                          formatCurrency(cashChange),
                        )
                      : stillToPay > 0
                        ? tString("recordPayment.modal.stillToPay").replace(
                            "{amount}",
                            formatCurrency(stillToPay),
                          )
                        : null}
                    {changeAfterTip(cashChange, typedTip)}
                  </p>
                ) : null}

                <DecimalInput
                  label={tString("recordPayment.modal.tip")}
                  min={0}
                  step={0.01}
                  maxFractionDigits={2}
                  currency={currency}
                  value={tipAmount}
                  onValueChange={setTipAmount}
                  isInvalid={
                    tipAmount.trim() !== "" &&
                    normalizeMoneyInput(tipAmount, currency) === null
                  }
                  errorMessage={
                    tipAmount.trim() !== "" &&
                    normalizeMoneyInput(tipAmount, currency) === null
                      ? tString("recordPayment.errors.tipInvalid")
                      : undefined
                  }
                  description={tString("recordPayment.modal.tipHint")}
                  data-testid="record-payment-tip"
                />
                <PriceSuggestion
                  value={tipAmount}
                  currency={currency}
                  onAccept={setTipAmount}
                />

                <LabelledSelect
                  label={tString("recordPayment.modal.method")}
                  selectedKeys={[String(selectedMethod)]}
                  data-testid="record-payment-method"
                  onOpenChange={setMethodListOpen}
                  onSelectionChange={(keys) => {
                    const key = Array.from(keys)[0];
                    if (key != null) {
                      setSelectedMethod(Number(key) as PaymentMethod);
                    }
                  }}
                >
                  {recordPaymentTenderOptions(locale, country).map((opt) => {
                    const suffix = recordPaymentMethodI18nSuffix(
                      opt.value,
                      locale,
                      country,
                    );
                    const label = methodOptionLabel(
                      opt.value,
                      tString,
                      locale,
                      country,
                    );
                    return (
                      <SelectItem
                        key={String(opt.value)}
                        textValue={label}
                        data-testid={`record-payment-tender-${suffix}`}
                      >
                        {label}
                      </SelectItem>
                    );
                  })}
                </LabelledSelect>

                {shownDrawerNotice === "failed" ? (
                  <div
                    className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-sm text-rose-900"
                    data-testid="cash-session-error"
                    role="alert"
                  >
                    <p>
                      {tString("recordPayment.errors.cashSessionLookupFailed")}
                    </p>
                    <Button
                      radius="full"
                      variant="bordered"
                      className={`mt-2 min-h-11 ${btnSecondaryNextUI}`}
                      onPress={() => void lookupCashSession()}
                    >
                      {tString("recordPayment.loadError.retry")}
                    </Button>
                  </div>
                ) : shownDrawerNotice === "checking" ? (
                  <div
                    className="rounded-xl border border-warm-200 bg-warm-50 px-3 py-2 text-sm text-ink-700"
                    data-testid="cash-session-checking"
                    role="status"
                  >
                    {tString("recordPayment.warnings.cashSessionChecking")}
                  </div>
                ) : shownDrawerNotice === "needed" ? (
                  businessId != null ? (
                    <OpenCashDrawer
                      businessId={businessId}
                      currency={currency}
                      suggestedFloat={suggestedOpeningFloat}
                      message={tString(
                        "recordPayment.warnings.cashSessionRequired",
                      )}
                      tString={tString}
                      onOpened={() => {
                        // Outruns a slower lookup that still says "closed".
                        lookupRef.current += 1;
                        setCashSessionLookupFailed(false);
                        setCashSessionOpen(true);
                      }}
                    />
                  ) : (
                    <p
                      className="rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900"
                      data-testid="cash-session-warning"
                      role="status"
                    >
                      {tString("recordPayment.warnings.cashSessionRequired")}
                    </p>
                  )
                ) : null}

                <Input
                  label={tString("recordPayment.modal.note")}
                  placeholder={tString("recordPayment.modal.notePlaceholder")}
                  value={note}
                  onValueChange={setNote}
                  description={tString("recordPayment.modal.noteHint")}
                />
              </form>
            )}
          </ModalBody>
          {heldShares && !settledSuccess && !paidByOthers ? (
            <div
              role="alert"
              // Outside the scrolling form: the answer to the button below it.
              className="shrink-0 border-t border-amber-200 bg-amber-50 px-6 py-3 text-sm text-amber-900"
              data-testid="record-payment-held-shares"
            >
              <p>{tString(`recordPayment.heldShares.${heldShares}`)}</p>
              <Button
                radius="full"
                variant="bordered"
                className={`mt-2 h-auto min-h-11 whitespace-normal py-2 ${btnSecondaryNextUI}`}
                isLoading={submitting}
                isDisabled={cashSubmitBlocked}
                onPress={() => void handleRecordPayment(true)}
              >
                {tString(
                  heldShares === "held"
                    ? "recordPayment.heldShares.release"
                    : "recordPayment.heldShares.retry",
                )}
              </Button>
            </div>
          ) : null}
          {settledSuccess || paidByOthers ? null : (
            <ModalFooter className="border-t border-warm-200">
              <Button
                variant="light"
                className="min-h-11"
                onPress={requestClose}
              >
                {tString("recordPayment.modal.cancel")}
              </Button>
              <Button
                type="submit"
                form={formId}
                radius="full"
                className={`min-h-11 ${btnPrimaryNextUI}`}
                isLoading={submitting}
                isDisabled={cashSubmitBlocked}
              >
                {tString("recordPayment.modal.submit")}
              </Button>
            </ModalFooter>
          )}
        </ModalContent>
      </Modal>
      {discardPrompt}
    </section>
  );
};
