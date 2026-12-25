"use client";

import React, { useCallback, useRef, useState } from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Input,
  useDisclosure,
} from "@nextui-org/react";
import {
  Check,
  Copy,
  Download,
  ExternalLink,
  Settings2,
  Printer,
  Share2,
  Users,
} from "lucide-react";
import QRCodeWithText from "../QRCodeWithText";
import { resolveQrStyle, type SavedQrStyle } from "../qrRender";
import { formatCurrency } from "@/api/currency";
import { intlLocaleFor } from "@/utils/intlLocale";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { StatusChip } from "@/components/ui/StatusChip";
import {
  btnPrimaryNextUI,
  btnSecondaryNextUI,
} from "@/components/ui/buttonStyles";
import { useBackToClose } from "../modals/useBackToClose";
import ConfirmationModal from "../modals/ConfirmationModal";
import { TableRowData } from "./TableRow";
import { downloadTableQR } from "./qrDownload";
import toast from "react-hot-toast";
import { markQRPreviewed } from "@/api/onboarding";
import { formatPreparedUnits } from "@/utils/formatPreparedUnits";
// L3-25: single source for the name cap — the same constant backs the BE
// binding tag, so the input must not carry its own literal.
import { MAX_TABLE_SEATS, TABLE_NAME_MAX_LENGTH } from "../tableNameLimits";
import { useSiteUrl } from "@/hooks/useSiteUrl";
import DuplicateNameHint from "./DuplicateNameHint";
import NumberStepper from "./NumberStepper";
import { unreachableHost } from "./guestAddress";

interface TableDetailModalProps {
  table: TableRowData;
  open: boolean;
  onClose: () => void;
  businessId: number;
  businessName?: string;
  // Business-level QR defaults used as a fallback when the row has no
  // per-table override yet.
  qrDefaults?: SavedQrStyle;
  // Currency code (USD / AED / EUR …) for the "Active bill" line.
  currency?: string;
  /** Prints this table's code alone. */
  onPrintQR?: () => void;
  isPrintingQR?: boolean;
  // Callbacks may return a promise; the modal awaits it to show a saving
  // indicator and, on rejection, resync its local draft to server truth.
  onToggleActive?: () => void | Promise<void>;
  onRename?: (name: string) => void | Promise<void>;
  // Persist a new seat count. Fires when the operator clicks +/- or
  // commits the input on blur. Omitted = capacity is read-only.
  onCapacityChange?: (capacity: number) => void | Promise<void>;
  onCustomizeQR?: (tableId: number) => void;
  /** Names of the venue's other tables, to warn about a repeated one. */
  otherNames?: readonly string[];
}

export default function TableDetailModal({
  table,
  open,
  onClose,
  businessId,
  businessName = "",
  qrDefaults,
  currency = "USD",
  onPrintQR,
  isPrintingQR = false,
  onToggleActive,
  onRename,
  onCapacityChange,
  onCustomizeQR,
  otherNames = [],
}: TableDetailModalProps) {
  const { locale } = useSimpleLocale();
  // Keys shared with the rest of the Tables tab.
  const tTables = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      const fullKey = `businessDashboard.dashboard.tableManager.${key}`;
      const result = getTranslation(fullKey, locale, params);
      return typeof result === "string" && result.length > 0 ? result : key;
    },
    [locale],
  );
  const tString = useCallback(
    (key: string): string => tTables(`detailModal.${key}`),
    [tTables],
  );
  // L3-29 / Root D: same branding key as QRCustomizationModal (required prop).
  const poweredByText = (() => {
    const result = getTranslation(
      "businessDashboard.dashboard.tableManager.qrCustomization.poweredBy",
      locale,
    );
    return typeof result === "string" && result.length > 0
      ? result
      : "Powered by Payverge";
  })();
  const siteUrl = useSiteUrl();
  const url = `${siteUrl}/t/${table.table_code}`;
  const privateHost = unreachableHost(siteUrl);
  const [copied, setCopied] = useState(false);
  const [nameDraft, setNameDraft] = useState(table.name);
  const [capacityDraft, setCapacityDraft] = useState<number>(
    Number.isFinite(table.capacity) && table.capacity > 0 ? table.capacity : 4,
  );
  // Tracks an in-flight rename/capacity/activation write so we can show a
  // brief saving indicator and resync drafts to server truth on failure.
  const [saving, setSaving] = useState(false);
  const [nameSaved, setNameSaved] = useState(false);
  // L3-25 residual: whitespace-only / empty rename needs visible feedback.
  const [renameError, setRenameError] = useState<string | null>(null);
  const [downloading, setDownloading] = useState(false);
  const recordedPreviewRef = useRef<string | null>(null);

  const handleQRRendered = useCallback(() => {
    if (!open || !table.table_code.trim()) return;
    const previewKey = `${businessId}:${table.id}`;
    if (recordedPreviewRef.current === previewKey) return;
    recordedPreviewRef.current = previewKey;
    void markQRPreviewed(businessId, table.id).catch(() => {
      // Keep the QR usable. Clearing the local guard lets a later reopen retry,
      // while server-side checkout continues to fail closed.
      recordedPreviewRef.current = null;
    });
  }, [businessId, open, table.id, table.table_code]);

  const qrStyle = resolveQrStyle(table, qrDefaults);

  const handleCopy = useCallback(async () => {
    try {
      await navigator.clipboard?.writeText(url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard blocked; the URL is also visible in the input field.
    }
  }, [url]);

  // On a phone the link usually goes on by chat, so sharing comes first.
  const canShare =
    typeof navigator !== "undefined" && typeof navigator.share === "function";
  const handleShare = useCallback(async () => {
    try {
      await navigator.share({ url });
    } catch {
      // Closing the share sheet is not a failure.
    }
  }, [url]);

  const handleDownload = async () => {
    if (downloading) return;
    setDownloading(true);
    try {
      await downloadTableQR(table.table_code, {
        style: qrStyle,
        businessName,
        tableName: table.name,
        poweredByText,
      });
    } catch (err) {
      console.error("QR download failed", err);
      toast.error(tTables("qrDownloadError"));
    } finally {
      setDownloading(false);
    }
  };

  const handleRenameCommit = useCallback(async (draft: string) => {
    const next = draft.trim();
    // L3-25 residual: whitespace-only or no-op renames must not leave the
    // draft showing text the server never accepted. Resync + surface why.
    if (!next) {
      setNameDraft(table.name);
      setRenameError(tString("nameRequired"));
      return;
    }
    if (next === table.name) {
      // Collapse pure whitespace / no-op edits back to server truth.
      setNameDraft(table.name);
      setRenameError(null);
      return;
    }
    if (!onRename) return;
    setSaving(true);
    setRenameError(null);
    try {
      await onRename(next);
      setNameSaved(true);
    } catch {
      // Parent already toasted; resync the draft to server truth so the
      // field doesn't keep showing the failed edit.
      setNameDraft(table.name);
    } finally {
      setSaving(false);
    }
  }, [table.name, onRename, tString]);

  // Seat saves go one after another, so the last number chosen is the one that
  // stays. A number chosen while a save runs waits, replacing any other waiting.
  const waitingSeats = useRef<{
    value: number;
    save: NonNullable<typeof onCapacityChange>;
  } | null>(null);
  const savingSeats = useRef(false);

  const commitCapacity = useCallback(
    async (next: number) => {
      if (!Number.isFinite(next)) return;
      const bounded = Math.max(1, Math.min(MAX_TABLE_SEATS, Math.trunc(next)));
      setCapacityDraft(bounded);
      if (!onCapacityChange) return;
      if (!savingSeats.current && bounded === table.capacity) return;
      waitingSeats.current = { value: bounded, save: onCapacityChange };
      if (savingSeats.current) return;

      savingSeats.current = true;
      setSaving(true);
      let stored = table.capacity;
      while (waitingSeats.current) {
        const { value, save }: { value: number; save: typeof onCapacityChange } =
          waitingSeats.current;
        waitingSeats.current = null;
        if (value === stored) continue;
        try {
          await save(value);
          stored = value;
        } catch {
          // The parent already said so. Show what is stored, unless a newer
          // number is about to be saved.
          if (!waitingSeats.current) {
            setCapacityDraft(
              Number.isFinite(stored) && stored > 0 ? stored : 4,
            );
          }
        }
      }
      savingSeats.current = false;
      setSaving(false);
    },
    [table.capacity, onCapacityChange],
  );

  // Deactivate (active → inactive) hides the table from the floor plan and
  // reads as deletion — ConfirmationModal first (L3-28). Activate stays
  // single-click (restoring a table is not destructive).
  const {
    isOpen: isDeactivateOpen,
    onOpen: onDeactivateOpen,
    onOpenChange: onDeactivateOpenChange,
    onClose: onDeactivateClose,
  } = useDisclosure();

  // The Back button closes the question first, then the table.
  useBackToClose(open, onClose);
  useBackToClose(isDeactivateOpen, onDeactivateClose);

  const runToggleActive = useCallback(async () => {
    if (!onToggleActive) return;
    setSaving(true);
    try {
      await onToggleActive();
    } catch {
      // Parent toasted; nothing local to resync (activation reads from table).
    } finally {
      setSaving(false);
    }
  }, [onToggleActive]);

  const handleToggleActiveClick = useCallback(() => {
    if (!onToggleActive) return;
    if (table.is_active) {
      onDeactivateOpen();
      return;
    }
    void runToggleActive();
  }, [onToggleActive, onDeactivateOpen, runToggleActive, table.is_active]);

  return (
    <>
    <Modal
      isOpen={open}
      onClose={onClose}
      size="2xl"
      scrollBehavior="inside"
      placement="center"
    >
      <ModalContent>
        {(close) => (
          <>
            <ModalHeader className="flex flex-col gap-1 pb-3 pe-12">
              <p className="text-[11px] font-semibold uppercase tracking-[0.18em] text-ink-500 font-mono">
                {table.table_code}
              </p>
              <div className="flex items-center justify-between gap-3">
                <h2 className="font-title text-2xl text-ink-950">
                  {table.name}
                </h2>
                {table.is_active ? (
                  <StatusChip
                    kind="table"
                    status={table.status}
                    labelOverride={tString(`status.${table.status}`)}
                  />
                ) : (
                  <StatusChip
                    tone="neutral"
                    label={tTables("tableStatus.inactive")}
                  />
                )}
              </div>
            </ModalHeader>

            <ModalBody className="gap-5">
              {privateHost ? (
                <p className="text-sm text-amber-800">
                  {tTables("printAll.privateBody", { host: privateHost })}
                </p>
              ) : null}

              {/* QR preview */}
              <div
                className="rounded-2xl border border-warm-100 bg-warm-50 p-4 flex items-center justify-center"
              >
                <QRCodeWithText
                  tableCode={table.table_code}
                  businessName={businessName}
                  tableName={table.name}
                  {...qrStyle}
                  size={240}
                  poweredByText={poweredByText}
                  ariaLabel={`${tString("qrCodeAria")} — ${table.name}`}
                  onRendered={handleQRRendered}
                />
              </div>

              {/* URL row + Copy */}
              <div className="flex items-center gap-2 rounded-xl border border-warm-100 bg-white px-3 py-2">
                <p className="text-[11px] font-semibold uppercase tracking-wider text-ink-500 shrink-0">
                  {tString("addressLabel")}
                </p>
                <p className="text-sm text-ink-800 font-mono truncate flex-1">
                  {url}
                </p>
                <button
                  type="button"
                  onClick={handleCopy}
                  aria-label={tString("copyTableUrl")}
                  className="inline-flex items-center gap-1.5 text-xs min-h-11 font-semibold text-brand hover:text-brand-dark transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand rounded px-2 py-1"
                >
                  {copied ? (
                    <Check className="w-3.5 h-3.5" />
                  ) : (
                    <Copy className="w-3.5 h-3.5" />
                  )}
                  {copied ? tString("copied") : tString("copy")}
                </button>
              </div>

              {/* QR actions */}
              <div className="flex flex-wrap gap-2">
                {canShare && (
                  <Button
                    startContent={
                      <Share2 className="w-4 h-4" aria-hidden="true" />
                    }
                    onPress={() => void handleShare()}
                    className={`min-h-11 ${btnPrimaryNextUI}`}
                  >
                    {tString("share")}
                  </Button>
                )}
                {onCustomizeQR && (
                  <Button
                    variant="bordered"
                    startContent={<Settings2 className="w-4 h-4" />}
                    onPress={() => onCustomizeQR(table.id)}
                  >
                    {tString("customize")}
                  </Button>
                )}
                {onPrintQR && table.is_active && (
                  <Button
                    variant="bordered"
                    className="min-h-11"
                    startContent={<Printer className="w-4 h-4" aria-hidden />}
                    isLoading={isPrintingQR}
                    onPress={onPrintQR}
                  >
                    {tString("printCode")}
                  </Button>
                )}
                {table.is_active ? (
                <Button
                  as="a"
                  href={`/t/${table.table_code}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  variant="light"
                  startContent={<ExternalLink className="w-4 h-4" />}
                >
                  {tString("openPreview")}
                </Button>
                ) : null}
              </div>
              {table.is_active ? (
                <p className="-mt-2 text-xs text-ink-500">
                  {tTables("guestLiveNotice")}
                </p>
              ) : null}

              {/* Quick details */}
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 rounded-xl border border-warm-100 bg-warm-50/60 p-3">
                <div className="flex items-center gap-2">
                  <Users
                    className="w-4 h-4 text-ink-400 shrink-0"
                    aria-hidden
                  />
                  <div>
                    <p className="text-[11px] font-semibold uppercase tracking-wider text-ink-500 mb-0.5">
                      {tString("seats")}
                    </p>
                    <p className="text-sm text-ink-900 tabular-nums">
                      {table.capacity > 0 ? table.capacity : "—"}
                    </p>
                  </div>
                </div>
                <div>
                  <p className="text-[11px] font-semibold uppercase tracking-wider text-ink-500 mb-0.5">
                    {tString("activeBill")}
                  </p>
                  {table.active_bill ? (
                    <p className="text-sm text-ink-900 tabular-nums">
                      {formatCurrency(
                        table.active_bill.total,
                        currency,
                        undefined,
                        intlLocaleFor(locale),
                      )}{" "}
                      ·{" "}
                      {formatPreparedUnits(
                        table.active_bill.physical_item_quantity,
                        tString,
                        "billItems",
                      )}
                    </p>
                  ) : (
                    <p className="text-sm text-ink-500">
                      {tString("noOpenBill")}
                    </p>
                  )}
                </div>
                <div>
                  <p className="text-[11px] font-semibold uppercase tracking-wider text-ink-500 mb-0.5">
                    {tString("activity")}
                  </p>
                  <p className="text-sm text-ink-700">
                    {table.is_active
                      ? tString("listedForGuests")
                      : tString("hiddenFromGuests")}
                  </p>
                </div>
              </div>

              {/* Edit details: rename + seats stepper. Both commit on Enter
                  or blur (or stepper click) so there's no separate Save
                  button to mind. */}
              {(onRename || onCapacityChange) && (
                <div className="rounded-xl border border-warm-100 bg-white px-3 py-3 space-y-4">
                  {onRename && (
                    <Input
                      label={tString("tableName")}
                      labelPlacement="outside"
                      placeholder={table.name}
                      value={nameDraft}
                      onValueChange={(v) => {
                        setNameDraft(v);
                        setNameSaved(false);
                        if (renameError) setRenameError(null);
                      }}
                      onBlur={() => void handleRenameCommit(nameDraft)}
                      // Leaving the field is what saves, so Enter leaves it.
                      onKeyDown={(e) => {
                        if (e.key === "Enter") e.currentTarget.blur();
                      }}
                      maxLength={TABLE_NAME_MAX_LENGTH}
                      isInvalid={Boolean(renameError)}
                      errorMessage={renameError ?? undefined}
                      classNames={{
                        label: "text-xs uppercase tracking-wider text-ink-500",
                      }}
                      description={
                        saving
                          ? tString("saving")
                          : nameSaved
                            ? tString("saved")
                            : `${nameDraft.length}/${TABLE_NAME_MAX_LENGTH} · ${tString("blurToCommit")}`
                      }
                      data-testid="rename-table-name"
                    />
                  )}
                  {onRename && (
                    <DuplicateNameHint
                      name={nameDraft}
                      otherNames={otherNames}
                      onUse={(name) => {
                        setNameDraft(name);
                        void handleRenameCommit(name);
                      }}
                      t={tTables}
                    />
                  )}
                  {onCapacityChange && (
                    <div>
                      <label
                        htmlFor="table-seats"
                        className="block text-xs uppercase tracking-wider text-ink-500 mb-1.5"
                      >
                        {tString("seats")}
                      </label>
                      <div className="flex flex-wrap items-center gap-2">
                        <NumberStepper
                          id="table-seats"
                          value={capacityDraft}
                          onChange={setCapacityDraft}
                          onCommit={(n) => void commitCapacity(n)}
                          max={MAX_TABLE_SEATS}
                          label={tString("seatsAtTable")}
                          decreaseLabel={tString("decreaseSeats")}
                          increaseLabel={tString("increaseSeats")}
                        />
                        <p className="text-xs text-ink-500">
                          {tString("seatsHelp")}
                        </p>
                      </div>
                    </div>
                  )}
                </div>
              )}

              {/* Out of the footer: next to the main actions these are one slip
                  away, and on a phone they hid the download. */}
              {onToggleActive && (
                <div className="flex flex-wrap items-center gap-2 border-t border-warm-100 pt-3">
                  <Button
                    variant="light"
                    className="min-h-11"
                    isLoading={saving}
                    onPress={handleToggleActiveClick}
                  >
                    {table.is_active
                      ? tString("deactivateTable")
                      : tString("activateTable")}
                  </Button>
                </div>
              )}
            </ModalBody>

            <ModalFooter className="flex flex-wrap items-center justify-end gap-3">
              <Button
                variant="bordered"
                radius="full"
                className={`min-h-11 ${btnSecondaryNextUI}`}
                onPress={close}
              >
                {tString("close")}
              </Button>
              <Button
                radius="full"
                className={`min-h-11 ${btnPrimaryNextUI}`}
                startContent={<Download className="w-4 h-4" />}
                isLoading={downloading}
                onPress={() => void handleDownload()}
              >
                {tString("downloadPng")}
              </Button>
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>

      <ConfirmationModal
        isOpen={isDeactivateOpen}
        onOpenChange={onDeactivateOpenChange}
        isDanger
        title={tString("confirmDeactivateTitle")}
        description={tString("confirmDeactivateDescription")}
        confirmLabel={tString("confirmDeactivateAction")}
        cancelLabel={tString("close")}
        onConfirm={() => runToggleActive()}
      />
    </>
  );
}
