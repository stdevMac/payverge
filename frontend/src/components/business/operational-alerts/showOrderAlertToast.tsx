import React from "react";
import toast from "react-hot-toast";
import { AlertTriangle, CheckCircle, X } from "lucide-react";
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

interface OrderToast {
  /** One toast per id: a repeated event replaces it. */
  id: string;
  title: string;
  body?: string;
  tone?: "warning" | "good";
  dismissLabel: string;
  action?: { label: string; onPress: () => void };
}

/** A new-order toast with the one thing to do about it. */
export function showOrderAlertToast({
  alertId,
  reviewLabel,
  onReview,
  ...toastProps
}: OrderAlertToast): void {
  showOrderToast({
    ...toastProps,
    id: `order-alert-${alertId}`,
    action: { label: reviewLabel, onPress: onReview },
  });
}

/** News about one order, at most three at a time. */
export function showOrderToast({
  id,
  title,
  body,
  tone = "warning",
  dismissLabel,
  action,
}: OrderToast): void {
  const Icon = tone === "good" ? CheckCircle : AlertTriangle;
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
      <Icon
        className={`h-5 w-5 shrink-0 ${
          tone === "good" ? "text-emerald-700" : "text-amber-700"
        }`}
        aria-hidden="true"
      />
      <div className="min-w-0 flex-1">
        <p className="break-words text-sm font-semibold text-ink-950">
          {title}
        </p>
        {body ? (
          <p className="mt-0.5 break-words text-sm text-ink-600">{body}</p>
        ) : null}
      </div>
      {action ? (
        <button
          type="button"
          className={`shrink-0 ${btnPrimary}`}
          onClick={() => {
            close();
            action.onPress();
          }}
        >
          {action.label}
        </button>
      ) : null}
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
