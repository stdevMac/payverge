"use client";

import React, { useState } from "react";
import {
  Button,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@nextui-org/react";
import type { Locale } from "@/i18n/localeRegistry";
import { storedText } from "@/lib/storedText";
import type { FailedFiscalJob } from "@/api/fiscal";
import { formatMoney } from "@/components/business/accounting/format";
import { DATE_SHORT, formatBusinessDateTime } from "@/utils/businessTime";
import { operatorBillDisplayNumber } from "@/lib/operatorBillNumber";
import { accountingSecondaryButtonClass } from "./accountingShared";

type FailedInvoicesListProps = {
  jobs: FailedFiscalJob[];
  locale: Locale;
  currency: string;
  businessTimezone: string | null;
  retrying: boolean;
  /** Omitted when the operator may not retry or issue. */
  onRetry?: (job: FailedFiscalJob) => void;
  /** The document was settled at the tax authority by hand. */
  onResolve?: (job: FailedFiscalJob) => void;
  onReview?: (job: FailedFiscalJob) => void;
  t: (key: string, params?: Record<string, string | number>) => string;
};

/** Invoices and credit notes that failed for good, so that no receipt exists. */
export default function FailedInvoicesList({
  jobs,
  locale,
  currency,
  businessTimezone,
  retrying,
  onRetry,
  onResolve,
  onReview,
  t,
}: FailedInvoicesListProps) {
  const [resolving, setResolving] = useState<FailedFiscalJob | null>(null);
  const billLabel = (job: FailedFiscalJob) =>
    operatorBillDisplayNumber({ id: job.bill_id, bill_number: job.bill_number });
  return (
    <section
      className="mb-4 rounded-xl border border-rose-200 bg-rose-50/60 p-3"
      aria-label={t("invoices.failed.title")}
      data-testid="failed-invoices"
    >
      <h4 className="text-sm font-semibold text-rose-900">
        {t("invoices.failed.title")}
      </h4>
      <p className="mt-0.5 text-xs text-ink-600">{t("invoices.failed.hint")}</p>
      <ul className="mt-2 divide-y divide-rose-100">
        {jobs.map((job) => {
          const bill = billLabel(job);
          return (
            <li
              key={job.id}
              data-testid={`failed-invoice-${job.id}`}
              className="flex flex-wrap items-center justify-between gap-3 py-2"
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-baseline gap-x-2 text-sm">
                  <span className="font-semibold text-ink-950">{bill}</span>
                  {job.table_label ? (
                    <span className="text-ink-600">{job.table_label}</span>
                  ) : null}
                  <span className="text-ink-600">
                    {job.action === "credit_note"
                      ? t("invoices.menu.creditNote")
                      : t("invoices.table.invoice")}
                  </span>
                  <span className="font-medium tabular-nums text-ink-900">
                    {formatMoney(job.amount, currency, locale)}
                  </span>
                  <span className="text-xs text-ink-500">
                    {formatBusinessDateTime(
                      job.created_at,
                      locale,
                      businessTimezone,
                      DATE_SHORT,
                    )}
                  </span>
                </div>
                <p className="mt-0.5 break-words text-xs text-rose-800">
                  {job.error_code === "credentials_expired"
                    ? t("invoices.failed.credentialsExpired")
                    : storedText(job.error_message || job.error_code, locale)}
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                {onReview && job.action === "issue_receipt" ? (
                  <button
                    type="button"
                    className={accountingSecondaryButtonClass}
                    onClick={() => onReview(job)}
                    aria-label={`${t("invoices.failed.changeCustomer")} ${bill}`}
                  >
                    {t("invoices.failed.changeCustomer")}
                  </button>
                ) : null}
                {onRetry ? (
                  <button
                    type="button"
                    className={accountingSecondaryButtonClass}
                    onClick={() => onRetry(job)}
                    disabled={retrying}
                    aria-label={`${t("invoices.menu.retry")} ${bill}`}
                  >
                    {t("invoices.menu.retry")}
                  </button>
                ) : null}
                {onResolve ? (
                  <button
                    type="button"
                    className={accountingSecondaryButtonClass}
                    onClick={() => setResolving(job)}
                    disabled={retrying}
                    aria-label={`${t("invoices.failed.resolve")} ${bill}`}
                  >
                    {t("invoices.failed.resolve")}
                  </button>
                ) : null}
              </div>
            </li>
          );
        })}
      </ul>
      <Modal
        isOpen={resolving !== null}
        onOpenChange={(open) => {
          if (!open) setResolving(null);
        }}
        size="md"
      >
        <ModalContent>
          {(onClose) => (
            <>
              <ModalHeader>{t("invoices.failed.resolveTitle")}</ModalHeader>
              <ModalBody>
                <p className="text-sm text-ink-700">
                  {t("invoices.failed.resolveBody", {
                    bill: resolving ? billLabel(resolving) : "",
                  })}
                </p>
              </ModalBody>
              <ModalFooter>
                <Button variant="light" onPress={onClose}>
                  {t("actions.cancel")}
                </Button>
                <Button
                  color="primary"
                  onPress={() => {
                    if (resolving) onResolve?.(resolving);
                    onClose();
                  }}
                  data-testid="failed-invoice-resolve-confirm"
                >
                  {t("invoices.failed.resolve")}
                </Button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>
    </section>
  );
}
