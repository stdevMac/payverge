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
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import { usePolling } from "@/hooks/usePolling";
import { readAskedForBill, storeAskedForBill } from "@/lib/guestLastBill";
import { formatBusinessTime } from "@/utils/businessTime";

const isLive = (status: ServiceCallSnapshot["status"]) =>
  status === "open" || status === "acknowledged";

/**
 * "Ask for the bill": one button that calls the staff to the table. It never
 * reserves the balance, so the table can still order, split or pay. The staff
 * see the open amount with the call. Afterwards it says when they were told, on
 * this phone also after a reload.
 */
export default function AskForBill({
  tableCode,
  billToken,
  billOpenedAt,
  primary,
  timezone,
}: {
  tableCode: string;
  billToken: string;
  /** A call from before this bill was made by the guests who sat here earlier. */
  billOpenedAt?: string;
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
    // A minute of slack, as on the server.
    const isEarlierGuests =
      Boolean(snapshot.askedAt && billOpenedAt) &&
      Date.parse(snapshot.askedAt!) + 60_000 < Date.parse(billOpenedAt!);
    if (
      snapshot.reason === "check" &&
      isLive(snapshot.status) &&
      !isEarlierGuests
    ) {
      setStatus(snapshot.status);
      if (snapshot.askedAt) setAskedAt(snapshot.askedAt);
      return;
    }
    // The staff closed the call, or see a later one instead: a table has one
    // open call, and asking for water replaces the bill. Offer to ask again.
    setStatus("none");
  }, [tableCode, billOpenedAt]);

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
    try {
      const next = await createServiceCall(tableCode, "check");
      const now = new Date().toISOString();
      storeAskedForBill(billToken, now);
      setAskedAt(now);
      setStatus(next);
      // The button goes away: keep the keyboard on its answer.
      answerRef.current?.focus();
    } catch (error) {
      const coolingDown =
        error instanceof Error && error.name === "ServiceCallCooldownError";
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
