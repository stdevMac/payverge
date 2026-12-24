import React from "react";
import toast from "react-hot-toast";
import { AlertTriangle, X } from "lucide-react";
import { btnGhostIcon, btnPrimary } from "@/components/ui/buttonStyles";

const MAX_ORDER_TOASTS = 3;
const ORDER_TOAST_MS = 10_000;
let visibleIds: string[] = [];

interface OrderAlertToast {
  alertId: number;
  title: string;
  body?: string;
  reviewLabel: string;
  dismissLabel: string;
  onReview: () => void;
}

/** A new-order toast with the one thing to do about it. */
export function showOrderAlertToast({
  alertId,
  title,
  body,
  reviewLabel,
  dismissLabel,
  onReview,
}: OrderAlertToast): void {
  const id = `order-alert-${alertId}`;
  const close = () => {
    visibleIds = visibleIds.filter((visible) => visible !== id);
    toast.dismiss(id);
  };

  visibleIds = [...visibleIds.filter((visible) => visible !== id), id];
  while (visibleIds.length > MAX_ORDER_TOASTS) {
    const oldest = visibleIds.shift();
    if (oldest) toast.remove(oldest);
  }

  toast.custom(
    <div
      role="status"
      className="flex w-full max-w-md items-center gap-3 rounded-xl border border-warm-200 bg-white px-4 py-3 shadow-lg"
    >
      <AlertTriangle
        className="h-5 w-5 shrink-0 text-amber-700"
        aria-hidden="true"
      />
      <div className="min-w-0 flex-1">
        <p className="break-words text-sm font-semibold text-ink-950">
          {title}
        </p>
        {body ? <p className="mt-0.5 text-sm text-ink-600">{body}</p> : null}
      </div>
      <button
        type="button"
        className={`shrink-0 ${btnPrimary}`}
        onClick={() => {
          close();
          onReview();
        }}
      >
        {reviewLabel}
      </button>
      <button
        type="button"
        aria-label={dismissLabel}
        className={`-mr-2 shrink-0 ${btnGhostIcon}`}
        onClick={close}
      >
        <X className="h-4 w-4" aria-hidden="true" />
      </button>
    </div>,
    { id, duration: ORDER_TOAST_MS },
  );
}
