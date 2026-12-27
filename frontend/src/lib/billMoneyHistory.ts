import type { BillHistoryEvent } from "@/api/bills";

type Translate = (key: string) => string;

export const paymentMethodLabel = (method: unknown, t: Translate): string => {
  const value = typeof method === "string" ? method.trim().toLowerCase() : "";
  switch (value) {
    case "":
      return t("voidRefund.paymentMethods.unknown");
    case "crypto":
      return t("voidRefund.paymentMethods.crypto");
    case "cross-chain":
    case "cross_chain":
      return t("voidRefund.paymentMethods.crossChain");
    case "plugin":
      return t("voidRefund.paymentMethods.plugin");
    case "cash":
    case "card":
    case "venmo":
    case "mercadopago":
    case "other":
      return t(`recordPayment.methods.${value}`);
    default: {
      const spaced = value.replace(/[_-]+/g, " ");
      return spaced.charAt(0).toUpperCase() + spaced.slice(1);
    }
  }
};

const dollars = (value: unknown): number => {
  const amount = Number(value ?? 0);
  return Number.isFinite(amount) ? amount : 0;
};

/**
 * Bill-timeline copy for refunds, voids, abandoned bills and any event this
 * version does not know. Shared by the bill modal and the bill list view.
 */
export function moneyHistoryCopy(
  entry: BillHistoryEvent,
  t: Translate,
  formatCurrency: (amount: number) => string,
): { title: string; body: string } {
  const details = entry.details ?? {};
  const reason = entry.reason?.trim();
  const reasonText = reason
    ? t("history.reasonLabel").replace("{reason}", () => reason)
    : "";

  switch (entry.event_type) {
    case "payment.recorded":
      return {
        title: t("history.events.paymentRecorded"),
        body: t("history.events.paymentRecordedDescription")
          .replace("{method}", () =>
            paymentMethodLabel(details.payment_method, t),
          )
          .replace("{amount}", () =>
            formatCurrency(dollars(details.amount) + dollars(details.tip_amount)),
          ),
      };
    case "payment.refunded":
      return {
        title: t("history.events.paymentRefunded"),
        body: [
          t("history.events.paymentRefundedDescription")
            .replace("{amount}", () =>
              formatCurrency(
                dollars(details.amount) + dollars(details.tip_amount),
              ),
            )
            .replace("{method}", () =>
              paymentMethodLabel(details.payment_method, t),
            ),
          reasonText,
        ]
          .filter(Boolean)
          .join(" "),
      };
    case "bill.voided":
      // Live View writes its own English reason; the rest is typed by staff.
      return {
        title: t("history.events.billVoided"),
        body:
          details.source === "live_view_clear"
            ? t("history.events.billVoidedCleared")
            : details.source === "live_view_merge"
              ? t("history.events.billVoidedMerged")
              : reasonText,
      };
    case "bill.abandoned":
      return {
        title: t("history.events.billAbandoned"),
        body: t("history.events.billAbandonedDescription"),
      };
    case "bill.crypto_paused":
      return {
        title: t("history.events.cryptoPaused"),
        body: t(
          details.cause !== "staff_payment"
            ? "history.events.cryptoPausedDescription"
            : details.split_share_ids
              ? "history.events.cryptoPausedShareDescription"
              : "history.events.cryptoPausedByPaymentDescription",
        ).replace(
          "{minutes}",
          () => String(details.minutes ?? 0),
        ),
      };
    case "loyalty.points_returned":
      return {
        title: t("history.events.pointsReturned"),
        body: t("history.events.pointsReturnedDescription").replace(
          "{points}",
          () => String(details.points ?? 0),
        ),
      };
    case "loyalty.points_retaken":
      return {
        title: t("history.events.pointsRetaken"),
        body: t("history.events.pointsRetakenDescription").replace(
          "{points}",
          () => String(details.points ?? 0),
        ),
      };
    case "bill.reopened": {
      const place =
        typeof details.former_place === "string" ? details.former_place : "";
      return {
        title: t("history.events.billReopened"),
        body: t(
          place
            ? "history.events.billReopenedDescription"
            : "history.events.billReopenedNoPlace",
        ).replace("{place}", () => place),
      };
    }
    default:
      return { title: t("history.events.unknown"), body: reasonText };
  }
}
