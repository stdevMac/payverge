"use client";

import { storedText } from "@/lib/storedText";
import React, { useEffect, useRef, useState } from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Textarea,
  Chip,
  RadioGroup,
  Radio,
} from "@nextui-org/react";
import toast from "react-hot-toast";
import { Ban, Undo2, History } from "lucide-react";
import {
  AlternativeBillPayment,
  BillAuditEntry,
  BillWithItemsResponse,
  Payment,
  getBillAudit,
  refundBillPayment,
  voidBill,
} from "@/api/bills";
import { formatCurrency as formatCurrencyIntl } from "@/api/currency";
import { useDiscardGuard } from "@/components/business/modals/useDiscardGuard";
import { useWithManagerPin } from "@/components/business/managerPin/ManagerPinProvider";
import { CryptoRefundPanel } from "@/components/business/CryptoRefundPanel";
import { useBillCapabilities } from "@/hooks/useBillCapabilities";
import { isOnChainPayment } from "@/lib/onChainPayment";
import { paymentMethodLabel } from "@/lib/billMoneyHistory";
import { PanelFailure } from "@/components/ui/AsyncState";
import { randomUUID } from "@/lib/randomUUID";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { formatBusinessDateTime } from "@/utils/businessTime";
import {
  getApiErrorCode,
  getApiErrorMessage,
  getApiErrorStatus,
  getSafeApiErrorMessage,
} from "@/utils/apiError";
import { operatorBillDisplayNumber } from "@/lib/operatorBillNumber";

// IMP-15: void + refund actions live in a single component embedded inside
// BillDetailsModal. Two distinct dialogs (void / refund) share a single
// reason-text + manager-PIN + Idempotency-Key contract. The audit section
// reads `/inside/bills/:bill_id/audit` (comp_void_audit rows the manager-PIN
// middleware persisted in IMP-14).

interface BillVoidRefundActionsProps {
  bill: BillWithItemsResponse;
  /** Re-fetch the parent bill after a successful action. */
  onRefresh: () => void;
  /** Close the parent BillDetailsModal after a successful void/refund. */
  onCloseParent: () => void;
  /** Called after a successful void (before the modal closes) so the parent
   * list can navigate somewhere the now-voided bill stays visible. */
  onVoided?: () => void;
  /** Currency code (USD / AED / …) — used to format amounts in the picker. */
  currency: string;
  /** Business IANA timezone (e.g. "America/Argentina/Buenos_Aires"); null/invalid
   * falls back to UTC so audit timestamps render in business wall-clock, not the
   * operator device's local time. */
  businessTimezone?: string | null;
}

const REASON_MIN_LENGTH = 3;

/**
 * No answer, only a gateway's, or 425 because the first request is still being
 * worked on: the void or refund may have been done.
 */
function outcomeUnknown(err: unknown): boolean {
  if (err instanceof Error && err.message === "PIN entry cancelled") return false;
  const status = getApiErrorStatus(err);
  return (
    status === undefined ||
    status === 425 ||
    status === 504 ||
    (status === 502 && getApiErrorMessage(err) === undefined)
  );
}

/**
 * Void rejections that carry a stable backend code get operator-tier copy the
 * same way floorErrorMessage does for Live View. Without this branch
 * getSafeApiErrorMessage surfaces the handler's raw English at a Spanish
 * manager — the leak b4f3c2f36 already fixed on the Liberar door (#704).
 */
function voidErrorMessage(err: unknown, t: (key: string) => string): string {
  if (getApiErrorCode(err) === "bill_void_kitchen_tickets_live") {
    return t("voidRefund.errors.kitchenTicketsLive");
  }
  if (getApiErrorCode(err) === "bill_void_payment_in_progress") {
    return t("voidRefund.errors.paymentInProgress");
  }
  if (getApiErrorCode(err) === "bill_void_delivery_out") {
    return t("voidRefund.errors.deliveryOut");
  }
  return getSafeApiErrorMessage(err, t("voidRefund.errors.voidFailed"));
}

/** Refund rejections with a stable backend code, localized the same way. */
function refundErrorMessage(err: unknown, t: (key: string) => string): string {
  switch (getApiErrorCode(err)) {
    case "refund_in_progress":
      return t("voidRefund.errors.refundInProgress");
    case "refund_state_unknown":
      return t("voidRefund.errors.refundStateUnknown");
    default:
      return getSafeApiErrorMessage(err, t("voidRefund.errors.refundFailed"));
  }
}

/** One-tap reasons. What is saved is the text the manager reads. */
const REFUND_REASONS = ["soldOut", "changedMind", "mistake"] as const;
type RefundReasonChoice = (typeof REFUND_REASONS)[number] | "other";

type RefundableTender =
  | { kind: "payment"; id: number; payment: Payment }
  | { kind: "alternative"; id: number; payment: AlternativeBillPayment };

const tenderRadioValue = (tender: RefundableTender): string =>
  `${tender.kind}:${tender.id}`;

// Crypto Payment tips arrive as DOLLARS (tip_amount); alt tenders arrive as
// CENTS (tip_amount_cents, models_json.go). Counting the tip shows the true
// money returned, matching what the backend reverses (R3-BP-5, ties to R3-BP-1).
const tenderTip = (tender: RefundableTender): number =>
  tender.kind === "payment"
    ? (tender.payment.tip_amount ?? 0)
    : (tender.payment.tip_amount_cents ?? 0) / 100;

export const BillVoidRefundActions: React.FC<BillVoidRefundActionsProps> = ({
  bill,
  onRefresh,
  onCloseParent,
  onVoided,
  currency,
  businessTimezone = null,
}) => {
  const { withManagerPin } = useWithManagerPin();
  const { canVoidOrRefund, canRequestCryptoRefund } = useBillCapabilities();
  const { locale } = useSimpleLocale();

  // Operator-tier translation helper (en/es). Strings live under
  // billManager.voidRefund.* alongside the rest of the bill UI.
  const t = React.useCallback(
    (key: string, params?: Record<string, string>): string => {
      const result = getTranslation(`billManager.${key}`, locale, params);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  // Operator-locale-aware number grouping (Audit A-04).
  const formatCurrency = (amount: number) =>
    formatCurrencyIntl(amount, currency, undefined, locale);

  const [voidOpen, setVoidOpen] = useState(false);
  const [voidReason, setVoidReason] = useState("");
  const [voidSubmitting, setVoidSubmitting] = useState(false);

  // A request whose answer never came keeps its key: pressing again repeats it
  // and gets the first answer instead of a second refund or a refusal.
  const attemptRef = useRef<{ request: string; key: string } | null>(null);
  const attemptKey = (request: string): string => {
    if (attemptRef.current?.request !== request) {
      attemptRef.current = { request, key: randomUUID() };
    }
    return attemptRef.current.key;
  };

  const [refundOpen, setRefundOpen] = useState(false);
  const [refundChoice, setRefundChoice] = useState<RefundReasonChoice | null>(
    null,
  );
  const [refundNote, setRefundNote] = useState("");
  const refundReason =
    refundChoice === null || refundChoice === "other"
      ? refundNote
      : t(`voidRefund.refundModal.reasons.${refundChoice}`);
  const [refundPaymentId, setRefundPaymentId] = useState<string>("");
  const [refundSubmitting, setRefundSubmitting] = useState(false);
  const { requestClose: closeVoid, prompt: voidPrompt } = useDiscardGuard({
    isOpen: voidOpen,
    isDirty: voidReason.trim() !== "",
    isSaving: voidSubmitting,
    onClose: () => setVoidOpen(false),
  });
  // Only typed text is asked about; a ready-made reason is one tap to repeat.
  const { requestClose: closeRefund, prompt: refundPrompt } = useDiscardGuard({
    isOpen: refundOpen,
    isDirty: refundNote.trim() !== "",
    isSaving: refundSubmitting,
    onClose: () => setRefundOpen(false),
  });

  const [auditLoading, setAuditLoading] = useState(false);
  const [auditEntries, setAuditEntries] = useState<BillAuditEntry[]>([]);
  const [auditFailed, setAuditFailed] = useState(false);

  const billRow = bill.bill;
  const billStatus = billRow.status;
  const confirmedPayments: Payment[] = (billRow.payments ?? []).filter(
    (p) => p.status === "confirmed",
  );
  // On-chain payments have their own refund flow (CryptoRefundPanel).
  const onChainPayments = confirmedPayments.filter(isOnChainPayment);
  // A refund that was interrupted stays refund_pending; refunding again lets the
  // backend finish it.
  const refundablePayments = (billRow.payments ?? []).filter(
    (p) =>
      (p.status === "confirmed" || p.status === "refund_pending") &&
      !isOnChainPayment(p),
  );
  const refundableAlternativePayments: AlternativeBillPayment[] = (
    billRow.alternative_payments ?? []
  ).filter((p) => p.status === "confirmed");
  const refundableTenders: RefundableTender[] = [
    ...refundablePayments.map((payment) => ({
      kind: "payment" as const,
      id: payment.id,
      payment,
    })),
    ...refundableAlternativePayments.map((payment) => ({
      kind: "alternative" as const,
      id: payment.id,
      payment,
    })),
  ];

  // Voiding makes sense before any money has landed. Once paid/closed/voided
  // the operator must refund individual payments instead.
  const canVoid =
    canVoidOrRefund && billStatus === "open" && billRow.paid_amount === 0;
  const canRefund = canVoidOrRefund && refundableTenders.length > 0;
  const chosenTender = refundableTenders.find(
    (tender) => tenderRadioValue(tender) === refundPaymentId,
  );

  const loadAudit = React.useCallback(async () => {
    setAuditLoading(true);
    try {
      const data = await getBillAudit(billRow.id);
      setAuditEntries(data.entries ?? []);
      setAuditFailed(false);
    } catch (error) {
      // Non-fatal — the operator can still void/refund without the log.
      console.error("Failed to load bill audit log:", error);
      setAuditFailed(true);
    } finally {
      setAuditLoading(false);
    }
  }, [billRow.id]);

  useEffect(() => {
    void loadAudit();
  }, [loadAudit]);

  const openVoid = () => {
    setVoidReason("");
    setVoidOpen(true);
  };

  const openRefund = () => {
    setRefundChoice(null);
    setRefundNote("");
    setRefundPaymentId(
      refundableTenders[0] ? tenderRadioValue(refundableTenders[0]) : "",
    );
    setRefundOpen(true);
  };

  const handleVoidSubmit = async () => {
    const reason = voidReason.trim();
    if (reason.length < REASON_MIN_LENGTH) {
      toast.error(t("voidRefund.errors.reasonTooShort"));
      return;
    }
    const idempotencyKey = attemptKey(`void:${billRow.id}:${reason}`);
    setVoidSubmitting(true);
    try {
      await withManagerPin(
        (pin) =>
          voidBill(
            billRow.id,
            { reason },
            { pin, idempotencyKey },
          ),
        {
          title: t("voidRefund.pin.confirmVoidTitle"),
          description: t("voidRefund.pin.voidDescription").replace(
            "{billNumber}",
            operatorBillDisplayNumber(billRow),
          ),
        },
      );
      attemptRef.current = null;
      toast.success(t("voidRefund.toasts.voided"));
      setVoidOpen(false);
      onRefresh();
      void loadAudit();
      // Land the operator on a list that still shows the voided bill before
      // the modal unmounts (the bill just left the Active tab).
      onVoided?.();
      onCloseParent();
    } catch (error) {
      if (outcomeUnknown(error)) {
        toast.error(t("voidRefund.errors.outcomeUnknown"), { duration: 10_000 });
        return;
      }
      attemptRef.current = null;
      const message = error instanceof Error ? error.message : "";
      if (message === "PIN entry cancelled") {
        return;
      }
      toast.error(voidErrorMessage(error, t));
    } finally {
      setVoidSubmitting(false);
    }
  };

  const handleRefundSubmit = async () => {
    const reason = refundReason.trim();
    if (reason.length < REASON_MIN_LENGTH) {
      toast.error(t("voidRefund.errors.reasonTooShort"));
      return;
    }
    const [refundKind, refundID] = refundPaymentId.split(":");
    const numericPaymentId = Number(refundID);
    if (!Number.isFinite(numericPaymentId) || numericPaymentId <= 0) {
      toast.error(t("voidRefund.errors.selectPayment"));
      return;
    }
    if (refundKind !== "payment" && refundKind !== "alternative") {
      toast.error(t("voidRefund.errors.selectPayment"));
      return;
    }
    const idempotencyKey = attemptKey(
      `refund:${billRow.id}:${refundPaymentId}:${reason}`,
    );
    setRefundSubmitting(true);
    try {
      await withManagerPin(
        (pin) =>
          refundBillPayment(
            billRow.id,
            refundKind === "alternative"
              ? { alternative_payment_id: numericPaymentId, reason }
              : { payment_id: numericPaymentId, reason },
            { pin, idempotencyKey },
          ),
        {
          title: t("voidRefund.pin.confirmRefundTitle"),
          description: t("voidRefund.pin.refundDescription").replace(
            "{billNumber}",
            operatorBillDisplayNumber(billRow),
          ),
        },
      );
      attemptRef.current = null;
      toast.success(t("voidRefund.toasts.refunded"));
      setRefundOpen(false);
      onRefresh();
      void loadAudit();
    } catch (error) {
      if (outcomeUnknown(error)) {
        toast.error(t("voidRefund.errors.outcomeUnknown"), { duration: 10_000 });
        return;
      }
      attemptRef.current = null;
      const message = error instanceof Error ? error.message : "";
      if (message === "PIN entry cancelled") {
        return;
      }
      toast.error(refundErrorMessage(error, t));
    } finally {
      setRefundSubmitting(false);
    }
  };

  const renderAuditAmount = (entry: BillAuditEntry) => {
    if (entry.amount_cents === undefined || entry.amount_cents === null) {
      return null;
    }
    return (
      <span className="text-xs font-medium text-ink-700">
        {formatCurrency(entry.amount_cents / 100)}
      </span>
    );
  };

  const renderAuditActionLabel = (entry: BillAuditEntry) => {
    const refused = entry.action?.endsWith("_refused") ?? false;
    const action = (entry.action || "").replace(/_refused$/, "");
    const color = refused
      ? "default"
      : action === "refund"
        ? "warning"
        : action === "void"
          ? "danger"
          : "default";
    const label =
      action === "refund"
        ? t("voidRefund.audit.refund")
        : action === "void"
          ? t("voidRefund.audit.void")
          : ["request", "approve", "reject", "submit"].includes(action)
            ? t(`voidRefund.audit.${action}`)
            : action || t("voidRefund.audit.action");
    return (
      <Chip size="sm" variant="flat" color={color}>
        {refused ? t("voidRefund.audit.refused", { action: label }) : label}
      </Chip>
    );
  };

  return (
    <>
      {/* Action buttons live inline above the modal footer. Hidden when the
          bill is in a state that disallows the action (clearer than greyed-
          out buttons that confuse operators on busy services). */}
      {(canVoid || canRefund) && (
        <div className="flex flex-wrap gap-2">
          {canVoid && (
            <Button
              size="sm"
              variant="flat"
              startContent={<Ban className="w-4 h-4" />}
              onPress={openVoid}
              className="bg-rose-50 font-semibold text-rose-700 hover:bg-rose-100"
            >
              {t("voidRefund.actions.voidBill")}
            </Button>
          )}
          {canRefund && (
            <Button
              size="sm"
              variant="flat"
              startContent={<Undo2 className="w-4 h-4" />}
              onPress={openRefund}
              className="bg-amber-50 font-semibold text-amber-700 hover:bg-amber-100"
            >
              {t("voidRefund.actions.refundPayment")}
            </Button>
          )}
        </div>
      )}

      {/* Wave 4: noncustodial on-chain crypto refund lifecycle (honest states). */}
      {canRequestCryptoRefund &&
        onChainPayments.map((payment) => (
          <CryptoRefundPanel
            key={`crypto-refund-${payment.id}`}
            businessId={billRow.business_id}
            billId={billRow.id}
            payment={payment}
            onRefresh={onRefresh}
            onAction={() => void loadAudit()}
          />
        ))}

      {/* Audit log surface — IMP-15 acceptance criterion. Only renders when
          we have rows so the modal stays clean for fresh bills. */}
      {auditFailed && (
        <PanelFailure
          title={t("voidRefund.audit.loadError.title")}
          message={t("voidRefund.audit.loadError.message")}
          retryLabel={t("voidRefund.audit.loadError.retry")}
          onRetry={() => void loadAudit()}
          isRetrying={auditLoading}
        />
      )}
      {!auditFailed && (auditEntries.length > 0 || auditLoading) && (
        <div className="space-y-3 rounded-2xl border border-warm-200 bg-white p-4 shadow-sm shadow-warm-900/5">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 bg-amber-50 rounded-xl flex items-center justify-center">
              <History className="w-5 h-5 text-amber-700" />
            </div>
            <div>
              <h3 className="text-sm font-semibold uppercase tracking-wider text-ink-950">
                {t("voidRefund.audit.title")}
              </h3>
              <p className="text-sm text-ink-600">
                {t("voidRefund.audit.subtitle")}
              </p>
            </div>
          </div>

          {auditLoading ? (
            <p className="text-sm text-ink-500">{t("voidRefund.audit.loading")}</p>
          ) : auditEntries.length === 0 ? (
            <p className="text-sm text-ink-500">{t("voidRefund.audit.empty")}</p>
          ) : (
            <div className="space-y-2">
              {auditEntries.map((entry) => (
                <div
                  key={entry.id}
                  className="flex items-start justify-between gap-3 rounded-2xl border border-warm-200/80 bg-warm-50/50 px-3 py-2"
                >
                  <div className="min-w-0 space-y-1">
                    {renderAuditActionLabel(entry)}
                    {entry.reason && (
                      <p className="text-sm text-ink-600">
                        {storedText(entry.reason, locale)}
                      </p>
                    )}
                  </div>
                  <div className="flex flex-col items-end gap-1 text-right">
                    {renderAuditAmount(entry)}
                    <span className="whitespace-nowrap text-xs text-ink-500">
                      {formatBusinessDateTime(
                        entry.created_at,
                        locale,
                        businessTimezone,
                      )}
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Void confirmation modal */}
      <Modal
        isOpen={voidOpen}
        onClose={closeVoid}
        size="md"
      >
        <ModalContent className="overflow-hidden rounded-3xl border border-warm-200 bg-white shadow-2xl shadow-warm-900/15">
          <ModalHeader className="border-b border-warm-200/80 bg-warm-50/70 px-6 py-5 text-lg font-semibold text-ink-950">
            {t("voidRefund.voidModal.title").replace(
              "{billNumber}",
              operatorBillDisplayNumber(billRow),
            )}
          </ModalHeader>
          <ModalBody className="space-y-3 px-6 py-5">
            <p className="text-sm text-ink-600">
              {t("voidRefund.voidModal.warning")}
            </p>
            <Textarea
              label={t("voidRefund.reasonLabel")}
              placeholder={t("voidRefund.voidModal.reasonPlaceholder")}
              value={voidReason}
              onValueChange={setVoidReason}
              minRows={3}
              isRequired
            />
            <p className="text-xs text-ink-500">
              {t("voidRefund.minChars")}
            </p>
          </ModalBody>
          <ModalFooter className="border-t border-warm-200/80 bg-warm-50/70 px-6 py-4">
            <Button
              variant="light"
              onPress={closeVoid}
              isDisabled={voidSubmitting}
            >
              {t("voidRefund.cancel")}
            </Button>
            <Button
              onPress={handleVoidSubmit}
              isLoading={voidSubmitting}
              isDisabled={voidReason.trim().length < REASON_MIN_LENGTH}
              className="bg-rose-600 font-semibold text-white shadow-sm shadow-rose-200 hover:bg-rose-700"
            >
              {t("voidRefund.actions.voidBill")}
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>

      {/* Refund confirmation modal — pick a payment row + reason */}
      <Modal
        scrollBehavior="inside"
        isOpen={refundOpen}
        onClose={closeRefund}
        size="md"
      >
        <ModalContent className="overflow-hidden rounded-3xl border border-warm-200 bg-white shadow-2xl shadow-warm-900/15">
          <ModalHeader className="border-b border-warm-200/80 bg-warm-50/70 px-6 py-5 text-lg font-semibold text-ink-950">{t("voidRefund.actions.refundPayment")}</ModalHeader>
          <ModalBody className="space-y-4 px-6 py-5">
            {chosenTender ? (
              <p className="text-sm text-ink-700">
                {t(
                  // Cash and the like are handed back here; a provider payment
                  // is sent back by the provider.
                  chosenTender.kind === "alternative"
                    ? "voidRefund.refundModal.explanation"
                    : "voidRefund.refundModal.explanationProvider",
                ).replace("{amount}", () =>
                  formatCurrency(
                    chosenTender.payment.amount + tenderTip(chosenTender),
                  ),
                )}
              </p>
            ) : null}

            {chosenTender &&
            bill.refund_due &&
            bill.refund_due < chosenTender.payment.amount ? (
              <p className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900">
                {t("cancelRefund.wholePayment").replace("{due}", () =>
                  formatCurrency(bill.refund_due ?? 0),
                )}
              </p>
            ) : null}

            {refundableTenders.length === 0 ? (
              <p className="text-sm text-ink-500">
                {t("voidRefund.refundModal.noPayments")}
              </p>
            ) : (
              <RadioGroup
                label={t("voidRefund.refundModal.choosePayment")}
                value={refundPaymentId}
                onValueChange={setRefundPaymentId}
              >
                {refundableTenders.map((tender) => {
                  const payment = tender.payment;
                  const tipAmount = tenderTip(tender);
                  const totalDollars = payment.amount + tipAmount;
                  return (
                    <Radio key={tenderRadioValue(tender)} value={tenderRadioValue(tender)}>
                      <div className="flex items-center gap-3">
                        <span className="font-medium">
                          {paymentMethodLabel(payment.payment_method, t)}
                        </span>
                        <span className="text-sm text-ink-600">
                          {formatCurrency(totalDollars)}
                        </span>
                        {tipAmount > 0 && (
                          <span className="text-xs text-ink-500">
                            {t("voidRefund.refundModal.inclTip").replace(
                              "{amount}",
                              formatCurrency(tipAmount),
                            )}
                          </span>
                        )}
                        {payment.status === "refund_pending" && (
                          <Chip size="sm" variant="flat" color="warning">
                            {t("voidRefund.refundModal.unfinished")}
                          </Chip>
                        )}
                      </div>
                    </Radio>
                  );
                })}
              </RadioGroup>
            )}

            <div className="space-y-2">
              <p id="refund-reason-label" className="text-sm text-ink-700">
                {t("voidRefund.reasonLabel")}
              </p>
              <div
                role="group"
                aria-labelledby="refund-reason-label"
                className="flex flex-wrap gap-2"
              >
                {([...REFUND_REASONS, "other"] as const).map((choice) => (
                  <Button
                    key={choice}
                    radius="full"
                    variant="bordered"
                    aria-pressed={refundChoice === choice}
                    isDisabled={refundSubmitting}
                    onPress={() => setRefundChoice(choice)}
                    className={`min-h-11 border px-4 text-sm font-medium ${
                      refundChoice === choice
                        ? "border-brand bg-brand text-white"
                        : "border-warm-200 bg-white text-ink-700"
                    }`}
                  >
                    {t(`voidRefund.refundModal.reasons.${choice}`)}
                  </Button>
                ))}
              </div>
            </div>
            {refundChoice === "other" ? (
              <div className="space-y-1">
                <Textarea
                  autoFocus
                  aria-label={t("voidRefund.reasonLabel")}
                  placeholder={t("voidRefund.refundModal.reasonPlaceholder")}
                  value={refundNote}
                  onValueChange={setRefundNote}
                  minRows={2}
                  isRequired
                />
                <p className="text-xs text-ink-600">
                  {t("voidRefund.minChars")}
                </p>
              </div>
            ) : null}
          </ModalBody>
          <ModalFooter className="border-t border-warm-200/80 bg-warm-50/70 px-6 py-4">
            <Button
              variant="light"
              onPress={closeRefund}
              isDisabled={refundSubmitting}
            >
              {t("voidRefund.cancel")}
            </Button>
            <Button
              onPress={handleRefundSubmit}
              isLoading={refundSubmitting}
              isDisabled={
                !refundPaymentId ||
                refundReason.trim().length < REASON_MIN_LENGTH
              }
              className="bg-amber-700 font-semibold text-white shadow-sm shadow-amber-200 hover:bg-amber-800"
            >
              {t("voidRefund.actions.refundPayment")}
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
      {voidPrompt}
      {refundPrompt}
    </>
  );
};
