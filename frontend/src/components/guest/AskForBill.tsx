"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { Button } from "@nextui-org/react";
import { Check, Hand } from "lucide-react";
import toast from "react-hot-toast";
import {
  createServiceCall,
  getServiceCallStatus,
  type ServiceCallSnapshot,
} from "@/api/bills";
import { requestAlternativePayment } from "@/api/alternativePayments";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import { usePolling } from "@/hooks/usePolling";
import { readAskedForBill, storeAskedForBill } from "@/lib/guestLastBill";
import { PaymentMethod, asMoneyString } from "@/types/alternativePayments";
import { getApiErrorCode } from "@/utils/apiError";
import { formatBusinessTime } from "@/utils/businessTime";

const isLive = (status: ServiceCallSnapshot["status"]) =>
  status === "open" || status === "acknowledged";

/**
 * "Ask for the bill": one button that calls the staff to the table. Where only
 * they can take the money, it also sends them the amount. Afterwards it says
 * when they were told, on this phone also after a reload.
 */
export default function AskForBill({
  tableCode,
  billToken,
  amount,
  counterReady,
  primary,
  timezone,
}: {
  tableCode: string;
  billToken: string;
  /** What is left to pay, in the venue's currency. */
  amount: number;
  /** The venue can settle a payment taken by the staff. */
  counterReady: boolean;
  /** Nothing can be paid from the phone, so this is the main action. */
  primary: boolean;
  timezone?: string | null;
}) {
  const { t, currentLanguage } = useGuestTranslation();
  const [askedAt, setAskedAt] = useState<string | null>(null);
  const [status, setStatus] = useState<ServiceCallSnapshot["status"]>("none");
  const [sending, setSending] = useState(false);
  const sendingRef = useRef(false);
  const answerRef = useRef<HTMLDivElement>(null);

  const refresh = useCallback(async () => {
    const snapshot = await getServiceCallStatus(tableCode);
    if (sendingRef.current) return;
    if (snapshot.reason === "check" && isLive(snapshot.status)) {
      setStatus(snapshot.status);
      if (snapshot.askedAt) setAskedAt(snapshot.askedAt);
      return;
    }
    // The staff closed the call, or see a later one instead: a table has one
    // open call, and asking for water replaces the bill. Offer to ask again.
    setStatus("none");
  }, [tableCode]);

  useEffect(() => {
    setAskedAt(readAskedForBill(billToken));
    refresh().catch(() => undefined);
  }, [billToken, refresh]);

  const waiting = askedAt !== null && isLive(status);
  usePolling({
    callback: refresh,
    enabled: waiting,
    immediate: false,
    interval: 15_000,
  });

  const ask = async () => {
    if (sendingRef.current) return;
    sendingRef.current = true;
    setSending(true);
    // Either way of telling the staff is enough. They are only not told when
    // both fail. A payment request reserves the whole balance for some minutes,
    // which would refuse a card payment or a split the table chooses next, so
    // it is not sent while the bill can be paid from the phone.
    const [call, payment] = await Promise.allSettled([
      createServiceCall(tableCode, "check"),
      primary && counterReady && amount > 0
        ? requestAlternativePayment(
            billToken,
            asMoneyString(amount),
            PaymentMethod.CASH,
            t("bill.cashierGuestLabel"),
          )
        : Promise.reject(new Error("no counter")),
    ]);
    const paymentTold =
      (payment.status === "fulfilled" && payment.value.success) ||
      (payment.status === "rejected" &&
        getApiErrorCode(payment.reason) === "payment_request_pending");
    if (call.status === "fulfilled" || paymentTold) {
      const now = new Date().toISOString();
      storeAskedForBill(billToken, now);
      setAskedAt(now);
      setStatus(call.status === "fulfilled" ? call.value : "none");
      // The button goes away: keep the keyboard on its answer.
      answerRef.current?.focus();
    } else {
      const coolingDown =
        call.reason instanceof Error &&
        call.reason.name === "ServiceCallCooldownError";
      toast.error(
        t(coolingDown ? "serviceCall.cooldown" : "serviceCall.error"),
      );
    }
    sendingRef.current = false;
    setSending(false);
  };

  return (
    <div data-testid="ask-for-bill" className="space-y-2">
      <div
        ref={answerRef}
        tabIndex={-1}
        role="status"
        aria-live="polite"
        className="focus:outline-none"
      >
        {askedAt ? (
          <p className="flex items-center justify-center gap-2 rounded-xl bg-brand/10 px-4 py-3 text-center text-sm font-semibold text-brand-dark">
            <Check className="h-4 w-4 flex-shrink-0" strokeWidth={2} aria-hidden />
            <span>
              {t("bill.askedForBillAt", {
                time: formatBusinessTime(
                  askedAt,
                  currentLanguage || "en",
                  timezone ?? null,
                ),
              })}
              {status === "acknowledged" ? (
                <span className="block font-normal">
                  {t("serviceCall.onTheWay")}
                </span>
              ) : null}
            </span>
          </p>
        ) : null}
      </div>
      {waiting ? null : (
        <Button
          size="lg"
          onPress={() => void ask()}
          isLoading={sending}
          variant={primary && !askedAt ? "solid" : "bordered"}
          startContent={
            sending ? null : (
              <Hand className="h-5 w-5" strokeWidth={1.75} aria-hidden />
            )
          }
          className={`h-auto min-h-12 w-full whitespace-normal rounded-xl font-semibold ${
            primary && !askedAt
              ? "bg-brand text-white hover:bg-brand-dark"
              : "border-warm-200 bg-white text-ink-800 hover:border-ink-300"
          }`}
        >
          {t(askedAt ? "bill.askForBillAgain" : "bill.askForBill")}
        </Button>
      )}
    </div>
  );
}
