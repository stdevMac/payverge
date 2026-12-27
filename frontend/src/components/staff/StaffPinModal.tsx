"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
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
import { useInstance } from "@/hooks/useInstance";
import {
  requestLoginCode,
  setStaffPin,
  STAFF_PIN_MAX_DIGITS,
  STAFF_PIN_MIN_DIGITS,
} from "@/api/staff";
import { queryKeys } from "@/api/queryKeys";
import { getApiErrorCode } from "@/utils/apiError";

// PINs set through the API may be longer than the UI allows for a new one.
const CURRENT_PIN_MAX_DIGITS = 12;

const LOGIN_CODE_DIGITS = 6;

const ERROR_KEYS: Record<string, string> = {
  current_pin_required: "currentRequired",
  current_pin_invalid: "currentInvalid",
  pin_proof_invalid: "proofInvalid",
  RATE_LIMITED: "locked",
  STAFF_INACTIVE: "inactive",
};

type ProofStep = "currentPin" | "sendCode" | "loginCode";

export interface StaffPinModalProps {
  isOpen: boolean;
  onClose: () => void;
  businessId: string;
  staffId: number;
  /** Set when resetting someone else's PIN; omit for the signed-in person. */
  staffName?: string;
  /** The signed-in person must confirm the PIN they already have. */
  requireCurrentPin?: boolean;
  /** Email of the signed-in person, where a code can prove who they are. */
  email?: string;
  /** Replaces the usual explanation, e.g. when an action waits for the PIN. */
  intro?: string;
  onSaved?: (pin: string) => void;
}

/** Sets or resets a staff PIN. The PIN is never shown, before or after saving. */
export default function StaffPinModal({
  isOpen,
  onClose,
  businessId,
  staffId,
  staffName,
  requireCurrentPin = false,
  email,
  intro,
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
  // The server wants proof before the first PIN of somebody who may refund.
  const [askProof, setAskProof] = useState(false);
  const [loginCode, setLoginCode] = useState("");
  const [codeSent, setCodeSent] = useState(false);
  const [sendingCode, setSendingCode] = useState(false);
  // What the server asks for next gets the focus once it can take it.
  const [focusNext, setFocusNext] = useState<ProofStep | null>(null);
  const currentPinRef = useRef<HTMLInputElement>(null);
  const sendCodeRef = useRef<HTMLButtonElement>(null);
  const loginCodeRef = useRef<HTMLInputElement>(null);
  const { isOff } = useInstance();
  const canEmailCode = Boolean(email) && !isOff("email");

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
    setAskProof(false);
    setLoginCode("");
    setCodeSent(false);
    setFocusNext(null);
  }, [isOpen, requireCurrentPin, staffId]);

  useEffect(() => {
    if (!focusNext || saving || sendingCode) return;
    const refs = {
      currentPin: currentPinRef,
      sendCode: sendCodeRef,
      loginCode: loginCodeRef,
    };
    refs[focusNext].current?.focus();
    setFocusNext(null);
  }, [focusNext, saving, sendingCode]);

  const mismatch =
    confirmation.length >= pin.length && confirmation !== pin && pin !== "";
  const canSave =
    pin.length >= STAFF_PIN_MIN_DIGITS &&
    confirmation === pin &&
    (!askCurrent || currentPin.length >= STAFF_PIN_MIN_DIGITS) &&
    (!askProof || !canEmailCode || loginCode.length === LOGIN_CODE_DIGITS);

  const sendCode = async () => {
    if (!email || sendingCode) return;
    setSendingCode(true);
    setError(null);
    try {
      await requestLoginCode({ email, business_id: Number(businessId) });
      setCodeSent(true);
      setFocusNext("loginCode");
    } catch {
      setError(t("errors.codeNotSent"));
    } finally {
      setSendingCode(false);
    }
  };

  const save = async () => {
    if (!canSave || saving) return;
    setSaving(true);
    setError(null);
    try {
      await setStaffPin(
        staffId,
        pin,
        askCurrent ? currentPin : undefined,
        askProof ? loginCode : undefined,
      );
      toast.success(
        staffName ? t("savedFor", { name: staffName }) : t("saved"),
      );
      // Both lists say who has no PIN.
      for (const queryKey of [
        queryKeys.kiosk.roster(businessId),
        queryKeys.staff.list(businessId),
      ]) {
        void queryClient.invalidateQueries({ queryKey });
      }
      onSaved?.(pin);
      onClose();
    } catch (err) {
      const code = getApiErrorCode(err) ?? "";
      if (code === "current_pin_required") setAskCurrent(true);
      if (code === "current_pin_invalid") setCurrentPin("");
      if (code.startsWith("current_pin_")) setFocusNext("currentPin");
      if (code === "pin_proof_invalid") {
        setLoginCode("");
        setFocusNext("loginCode");
      }
      if (code === "pin_proof_required") {
        // Not a mistake: the dialog now asks for the proof.
        setAskProof(true);
        setFocusNext("sendCode");
        return;
      }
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
    ref?: React.Ref<HTMLInputElement>,
  ) => (
    <Input
      ref={ref}
      type="password"
      inputMode="numeric"
      autoComplete="off"
      label={label}
      value={value}
      maxLength={maxLength}
      onValueChange={(next) => onChange(next.replace(/\D/g, ""))}
      isInvalid={Boolean(invalidMessage)}
      errorMessage={invalidMessage}
      // Disabled, the field would drop the focus out of the dialog.
      isReadOnly={saving}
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
              {intro ? `${intro} ` : null}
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
                  undefined,
                  currentPinRef,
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
            {askProof ? (
              <div className="space-y-3 rounded-xl border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900">
                <p role="status">
                  {canEmailCode
                    ? t(codeSent ? "codeSent" : "proof", { email: email ?? "" })
                    : t("proofNoEmail")}
                </p>
                {canEmailCode ? (
                  <>
                    <Button
                      ref={sendCodeRef}
                      variant="bordered"
                      className="min-h-11"
                      onPress={() => void sendCode()}
                      isLoading={sendingCode}
                      isDisabled={saving}
                    >
                      {t(codeSent ? "resendCode" : "sendCode")}
                    </Button>
                    <Input
                      ref={loginCodeRef}
                      inputMode="numeric"
                      autoComplete="one-time-code"
                      label={t("code")}
                      value={loginCode}
                      maxLength={LOGIN_CODE_DIGITS}
                      onValueChange={(next) =>
                        setLoginCode(next.replace(/\D/g, ""))
                      }
                      isReadOnly={saving}
                    />
                  </>
                ) : null}
              </div>
            ) : null}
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
