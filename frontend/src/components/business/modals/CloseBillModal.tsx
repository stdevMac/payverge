"use client";

import React from "react";
import toast from "react-hot-toast";
import { closeBill, type Bill } from "@/api/bills";
import { getApiErrorData } from "@/utils/apiError";
import ConfirmationModal from "./ConfirmationModal";
import { useBillCapabilities } from "@/hooks/useBillCapabilities";
import { useBackToClose } from "./useBackToClose";

const REFUSAL_MESSAGES: Record<string, string> = {
  bill_unpaid_remaining: "messages.closeBillUnpaid",
  bill_live_kitchen: "messages.closeBillLiveKitchen",
};

interface CloseBillModalProps {
  /** The bill waiting for confirmation; null keeps the dialog closed. */
  bill: Pick<Bill, "id"> | null;
  onDismiss: () => void;
  /** Runs only after the backend closed the bill. */
  onClosed: (billId: number) => void | Promise<void>;
  /** Translator for the `billManager` copy. */
  tString: (key: string) => string;
}

/**
 * The one way to close a bill from the dashboard: always asks first and reports
 * the result. The backend refuses a bill with money left to pay or orders still
 * in the kitchen, so those refusals say what to do instead of "try again".
 */
export default function CloseBillModal({
  bill,
  onDismiss,
  onClosed,
  tString,
}: CloseBillModalProps) {
  useBackToClose(bill !== null, onDismiss);
  const { canVoidOrRefund } = useBillCapabilities();
  const handleConfirm = async () => {
    if (!bill) return;
    try {
      await closeBill(bill.id);
    } catch (error) {
      console.error("Error closing bill:", error);
      const code = (getApiErrorData(error) as { code?: string } | undefined)
        ?.code;
      toast.error(
        tString(
          code === "bill_unpaid_remaining" && !canVoidOrRefund
            ? "messages.closeBillUnpaidStaff"
            : (code && REFUSAL_MESSAGES[code]) || "messages.closeBillError",
        ),
      );
      return;
    }
    toast.success(tString("messages.billClosed"));
    await onClosed(bill.id);
  };

  return (
    <ConfirmationModal
      isOpen={bill !== null}
      onOpenChange={onDismiss}
      isDanger
      title={tString("confirmation.closeBillTitle")}
      description={tString("confirmation.closeBillDescription")}
      confirmLabel={tString("confirmation.closeBillConfirm")}
      cancelLabel={tString("confirmation.closeBillCancel")}
      onConfirm={handleConfirm}
    />
  );
}
