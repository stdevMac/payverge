"use client";

import React, { useCallback, useEffect, useState } from "react";
import { useBackToClose } from "@/components/business/modals/useBackToClose";
import {
  Button,
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@nextui-org/react";
import { useQueryClient } from "@tanstack/react-query";
import toast from "react-hot-toast";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import {
  setStaffPin,
  STAFF_PIN_MAX_DIGITS,
  STAFF_PIN_MIN_DIGITS,
} from "@/api/staff";
import { queryKeys } from "@/api/queryKeys";
import { getApiErrorCode } from "@/utils/apiError";

// PINs set through the API may be longer than the UI allows for a new one.
const CURRENT_PIN_MAX_DIGITS = 12;

const ERROR_KEYS: Record<string, string> = {
  current_pin_required: "currentRequired",
  current_pin_invalid: "currentInvalid",
  RATE_LIMITED: "locked",
  STAFF_INACTIVE: "inactive",
};

export interface StaffPinModalProps {
  isOpen: boolean;
  onClose: () => void;
  businessId: string;
  staffId: number;
  /** Set when resetting someone else's PIN; omit for the signed-in person. */
  staffName?: string;
  /** The signed-in person must confirm the PIN they already have. */
  requireCurrentPin?: boolean;
  onSaved?: () => void;
}

/** Sets or resets a staff PIN. The PIN is never shown, before or after saving. */
export default function StaffPinModal({
  isOpen,
  onClose,
  businessId,
  staffId,
  staffName,
  requireCurrentPin = false,
  onSaved,
}: StaffPinModalProps) {
  useBackToClose(isOpen, onClose);
  const { locale } = useSimpleLocale();
  const queryClient = useQueryClient();
  const [currentPin, setCurrentPin] = useState("");
  const [pin, setPin] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The server may know of a PIN this screen did not.
  const [askCurrent, setAskCurrent] = useState(requireCurrentPin);

  const t = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      const v = getTranslation(`managerPin.set.${key}`, locale, params);
      return typeof v === "string" ? v : key;
    },
    [locale],
  );

  useEffect(() => {
    setCurrentPin("");
    setPin("");
    setConfirmation("");
    setError(null);
    setAskCurrent(requireCurrentPin);
  }, [isOpen, requireCurrentPin, staffId]);

  const mismatch =
    confirmation.length >= pin.length && confirmation !== pin && pin !== "";
  const canSave =
    pin.length >= STAFF_PIN_MIN_DIGITS &&
    confirmation === pin &&
    (!askCurrent || currentPin.length >= STAFF_PIN_MIN_DIGITS);

  const save = async () => {
    if (!canSave || saving) return;
    setSaving(true);
    setError(null);
    try {
      await setStaffPin(staffId, pin, askCurrent ? currentPin : undefined);
      toast.success(
        staffName ? t("savedFor", { name: staffName }) : t("saved"),
      );
      void queryClient.invalidateQueries({
        queryKey: queryKeys.kiosk.roster(businessId),
      });
      onSaved?.();
      onClose();
    } catch (err) {
      const code = getApiErrorCode(err) ?? "";
      if (code === "current_pin_required") setAskCurrent(true);
      if (code === "current_pin_invalid") setCurrentPin("");
      setError(t(`errors.${ERROR_KEYS[code] ?? "generic"}`));
    } finally {
      setSaving(false);
    }
  };

  const pinInput = (
    label: string,
    value: string,
    onChange: (next: string) => void,
    maxLength: number = STAFF_PIN_MAX_DIGITS,
    invalidMessage?: string,
  ) => (
    <Input
      type="password"
      inputMode="numeric"
      autoComplete="off"
      label={label}
      value={value}
      maxLength={maxLength}
      onValueChange={(next) => onChange(next.replace(/\D/g, ""))}
      isInvalid={Boolean(invalidMessage)}
      errorMessage={invalidMessage}
      isDisabled={saving}
    />
  );

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      size="sm"
      placement="center"
      isDismissable={!saving}
      hideCloseButton={saving}
    >
      <ModalContent>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void save();
          }}
        >
          <ModalHeader>
            {staffName
              ? t("titleFor", { name: staffName })
              : t(askCurrent ? "titleChange" : "title")}
          </ModalHeader>
          <ModalBody>
            <p className="text-sm text-ink-600">
              {t(staffName ? "descriptionReset" : "description", {
                min: STAFF_PIN_MIN_DIGITS,
                max: STAFF_PIN_MAX_DIGITS,
              })}
            </p>
            {askCurrent
              ? pinInput(
                  t("current"),
                  currentPin,
                  setCurrentPin,
                  CURRENT_PIN_MAX_DIGITS,
                )
              : null}
            {pinInput(t("new"), pin, setPin)}
            {pinInput(
              t("confirm"),
              confirmation,
              setConfirmation,
              STAFF_PIN_MAX_DIGITS,
              mismatch ? t("errors.mismatch") : undefined,
            )}
            {error ? (
              <p role="alert" className="text-sm font-medium text-danger">
                {error}
              </p>
            ) : null}
          </ModalBody>
          <ModalFooter>
            <Button variant="light" onPress={onClose} isDisabled={saving}>
              {t("cancel")}
            </Button>
            <Button
              type="submit"
              color="primary"
              isDisabled={!canSave}
              isLoading={saving}
            >
              {t("save")}
            </Button>
          </ModalFooter>
        </form>
      </ModalContent>
    </Modal>
  );
}
