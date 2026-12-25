"use client";

import React, { useCallback } from "react";
import toast from "react-hot-toast";
import { formatCurrency } from "@/api/currency";
import { useBillCapabilities } from "@/hooks/useBillCapabilities";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";

/**
 * Cancelling never moves money, and most staff cannot refund. These say so
 * before and after an order, dish or delivery on a paid bill is cancelled.
 */
export function useCancelRefundText() {
  const { locale } = useSimpleLocale();
  const { canVoidOrRefund } = useBillCapabilities();
  return useCallback(
    (key: "paid" | "due", amount: number, currency?: string): string =>
      String(
        getTranslation(
          `billManager.cancelRefund.${key}${canVoidOrRefund ? "" : "Staff"}`,
          locale,
        ),
      ).replace("{amount}", () =>
        formatCurrency(amount, currency || "USD", undefined, locale),
      ),
    [canVoidOrRefund, locale],
  );
}

export function PaidCancelNotice({
  paid,
  currency,
}: {
  paid: number;
  currency?: string;
}) {
  const text = useCancelRefundText();
  if (!(paid > 0)) return null;
  return (
    <p
      data-testid="paid-cancel-notice"
      className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900"
    >
      {text("paid", paid, currency)}
    </p>
  );
}

/**
 * Tells what has to go back to the guest. Stays longer than other toasts. The
 * amount is the total of the bill, so a newer one takes the older one's place.
 */
export function useRefundDueToast() {
  const text = useCancelRefundText();
  return useCallback(
    (due: number | undefined, currency?: string, billId?: number) => {
      if (due && due > 0) {
        toast(text("due", due, currency), {
          duration: 15_000,
          ...(billId ? { id: `refund-due-${billId}` } : {}),
        });
      }
    },
    [text],
  );
}

/** On the bill, for as long as the money is owed back. */
export function RefundDueNotice({
  due,
  currency,
}: {
  due: number;
  currency?: string;
}) {
  const text = useCancelRefundText();
  if (!(due > 0)) return null;
  return (
    <p
      data-testid="refund-due"
      className="rounded-2xl border border-amber-200 bg-amber-50 p-4 text-sm font-medium text-amber-900"
    >
      {text("due", due, currency)}
    </p>
  );
}
