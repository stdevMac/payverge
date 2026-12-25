"use client";

import { useCallback, useId, useRef, useState } from "react";
import {
  Button,
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  SelectItem,
} from "@nextui-org/react";
import { Check } from "lucide-react";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import {
  btnPrimaryNextUI,
  btnSecondaryNextUI,
} from "@/components/ui/buttonStyles";

import { createPrinter, testPrint, type Printer } from "@/api/print";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { useApiErrorMessage } from "@/i18n/useApiErrorMessage";
import { getApiErrorCode, getApiErrorMessage } from "@/utils/apiError";
import { useIframePrint } from "./useIframePrint";
import { useDiscardGuard } from "../modals/useDiscardGuard";

interface Props {
  businessId: number;
  open: boolean;
  onClose: () => void;
  /** Called as soon as the printer exists; the wizard stays on its last step. */
  onCreated: (printer: Printer) => void;
  /** The printer this browser prints for, if any. */
  stationPrinterId: number | null;
  onUseThisDevice: (printerId: number) => void;
}

export default function AddPrinterWizard({
  businessId,
  open,
  onClose,
  onCreated,
  stationPrinterId,
  onUseThisDevice,
}: Props) {
  const { locale } = useSimpleLocale();
  const t = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      const result = getTranslation(`printers.${key}`, locale, params);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );
  const apiErrorMessage = useApiErrorMessage();
  const describeError = (e: unknown): string =>
    getApiErrorCode(e) || getApiErrorMessage(e)
      ? apiErrorMessage(e)
      : (e as Error)?.message || String(e);
  const { print } = useIframePrint();

  const formId = useId();
  const nameRef = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [nameMissing, setNameMissing] = useState(false);
  const [role, setRole] = useState("bill");
  const [paperWidth, setPaperWidth] = useState("80");
  const [created, setCreated] = useState<Printer | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [testing, setTesting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Bumped on close, so a slow save cannot reopen on its last step.
  const session = useRef(0);

  const usesThisDevice = created !== null && stationPrinterId === created.id;

  const handleClose = () => {
    session.current += 1;
    setName("");
    setNameMissing(false);
    setRole("bill");
    setPaperWidth("80");
    setCreated(null);
    setError(null);
    onClose();
  };

  // Once it is being saved there is nothing left to lose.
  const { requestClose, prompt } = useDiscardGuard({
    isOpen: open,
    isDirty:
      created === null &&
      !submitting &&
      (name.trim() !== "" || role !== "bill" || paperWidth !== "80"),
    onClose: handleClose,
  });

  async function handleSave(event: React.FormEvent) {
    event.preventDefault();
    if (submitting) return;
    const trimmedName = name.trim();
    if (!trimmedName) {
      setNameMissing(true);
      nameRef.current?.focus();
      return;
    }
    const startedIn = session.current;
    setSubmitting(true);
    setError(null);
    try {
      const printer = await createPrinter(businessId, {
        name: trimmedName,
        role,
        transport: "browser",
        paper_width_mm: Number(paperWidth),
      });
      if (session.current === startedIn) setCreated(printer);
      onCreated(printer);
    } catch (e) {
      if (session.current === startedIn) setError(describeError(e));
    } finally {
      setSubmitting(false);
    }
  }

  async function handleTest() {
    if (!created || testing) return;
    setTesting(true);
    setError(null);
    try {
      const job = await testPrint(businessId, created.id);
      if (job.payload_html) await print(job.payload_html);
    } catch (e) {
      setError(describeError(e));
    } finally {
      setTesting(false);
    }
  }

  const errorLine = error ? (
    <div role="alert" className="text-sm text-rose-700">
      {error}
    </div>
  ) : null;

  return (
    <>
      <Modal scrollBehavior="inside" isOpen={open} onClose={requestClose}>
        <ModalContent>
          <ModalHeader>
            {created
              ? t("wizard.createdTitle", { name: created.name })
              : t("wizard.title")}
          </ModalHeader>
          {created ? (
            <>
              <ModalBody className="space-y-4">
                <div className="rounded-2xl border border-warm-200 bg-warm-50/70 p-4">
                  <p className="font-medium text-ink-950" aria-live="polite">
                    {usesThisDevice ? (
                      <span className="flex items-center gap-2">
                        <Check
                          className="h-4 w-4 shrink-0 text-emerald-700"
                          aria-hidden="true"
                        />
                        {t("activeOnThisBrowser")}
                      </span>
                    ) : (
                      t("wizard.deviceQuestion")
                    )}
                  </p>
                  <p className="mt-1 text-sm text-ink-600">
                    {t(
                      usesThisDevice ? "wizard.deviceOn" : "wizard.deviceHint",
                    )}
                  </p>
                  {usesThisDevice ? null : (
                    <Button
                      radius="full"
                      className={`mt-3 min-h-11 ${btnPrimaryNextUI}`}
                      onPress={() => onUseThisDevice(created.id)}
                    >
                      {t("useOnThisBrowser")}
                    </Button>
                  )}
                </div>
                {errorLine}
              </ModalBody>
              <ModalFooter className="flex-wrap">
                <Button
                  variant="bordered"
                  radius="full"
                  className={`min-h-11 ${btnSecondaryNextUI}`}
                  isLoading={testing}
                  onPress={() => void handleTest()}
                >
                  {t("wizard.testTicket")}
                </Button>
                <Button
                  variant={usesThisDevice ? "solid" : "light"}
                  radius="full"
                  className={`min-h-11 ${usesThisDevice ? btnPrimaryNextUI : ""}`}
                  onPress={handleClose}
                >
                  {t(usesThisDevice ? "wizard.done" : "wizard.notNow")}
                </Button>
              </ModalFooter>
            </>
          ) : (
            <>
              <ModalBody>
                <form
                  id={formId}
                  noValidate
                  onSubmit={(event) => void handleSave(event)}
                  className="space-y-4"
                >
                  <Input
                    ref={nameRef}
                    label={t("wizard.nameLabel")}
                    placeholder={t("wizard.namePlaceholder")}
                    value={name}
                    onValueChange={(value) => {
                      setName(value);
                      setNameMissing(false);
                    }}
                    isInvalid={nameMissing}
                    errorMessage={t("wizard.nameRequired")}
                    isRequired
                  />
                  {/* L3-33: kitchen/bar roles must be creatable here — not only via edit. */}
                  <LabelledSelect
                    label={t("wizard.roleLabel")}
                    selectedKeys={[role]}
                    onSelectionChange={(keys) => {
                      const next = Array.from(keys)[0];
                      if (next != null) setRole(String(next));
                    }}
                    description={
                      role === "bar" ? t("wizard.roleBarHint") : undefined
                    }
                    data-testid="add-printer-role"
                  >
                    {[
                      { key: "bill", label: t("wizard.roleBillReceipt") },
                      { key: "kitchen", label: t("roleLabels.kitchen") },
                      { key: "bar", label: t("roleLabels.bar") },
                    ].map((opt) => (
                      <SelectItem key={opt.key} textValue={opt.label}>
                        {opt.label}
                      </SelectItem>
                    ))}
                  </LabelledSelect>
                  <LabelledSelect
                    label={t("wizard.paperWidthLabel")}
                    selectedKeys={[paperWidth]}
                    onSelectionChange={(keys) => {
                      const next = Array.from(keys)[0];
                      if (next != null) setPaperWidth(String(next));
                    }}
                  >
                    <SelectItem key="80">{t("wizard.paper80")}</SelectItem>
                    <SelectItem key="58">{t("wizard.paper58")}</SelectItem>
                  </LabelledSelect>
                  {errorLine}
                </form>
              </ModalBody>
              <ModalFooter>
                <Button
                  variant="light"
                  radius="full"
                  className="min-h-11"
                  onPress={requestClose}
                >
                  {t("wizard.cancel")}
                </Button>
                <Button
                  type="submit"
                  form={formId}
                  radius="full"
                  className={`min-h-11 ${btnPrimaryNextUI}`}
                  isLoading={submitting}
                >
                  {t("wizard.save")}
                </Button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>
      {prompt}
    </>
  );
}
