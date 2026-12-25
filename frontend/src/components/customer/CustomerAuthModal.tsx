"use client";

import React, { useState, useCallback, useEffect, useRef } from "react";
import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Input,
  Divider,
} from "@nextui-org/react";
import { Mail, User } from "lucide-react";
import { useCustomerAuth } from "@/contexts/CustomerAuthContext";
import { crmAPI, type Customer } from "@/api/crm";
import { useInstance } from "@/hooks/useInstance";
import { isPasswordTooLong } from "@/lib/fieldValidation";
import PasswordField from "@/components/auth/PasswordField";
import { guestPaymentToastMessage } from "@/components/guest/guestPaymentToast";
import { loadApiErrorCatalog, translateApiError } from "@/i18n/apiErrors";
import { guestPaymentErrorInfo } from "@/lib/guestPaymentErrors";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import { isValidEmail } from "@/lib/fieldValidation";
import { GuestDemoPersonalDataNotice } from "@/components/demo/DemoPersonalDataNotice";

interface CustomerAuthModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess?: (
    customerId: number,
    customerData: Customer,
  ) => void | Promise<void>;
  businessName?: string;
  defaultMode?: "login" | "register";
}

export default function CustomerAuthModal({
  isOpen,
  onClose,
  onSuccess,
  businessName,
  defaultMode = "login",
}: CustomerAuthModalProps) {
  // Footer actions sit where the cookie banner is pinned on a phone; a tap
  // on the banner would also count as a click outside and close the modal.
  useSuppressCookieBanner(isOpen);
  const { t: guestT, currentLanguage } = useGuestTranslation();
  const { isOff } = useInstance();
  const emailOff = isOff("email");
  const { login, register } = useCustomerAuth();
  const [mode, setMode] = useState<"login" | "register">(defaultMode);
  // Password-reset request, shown in place of the sign-in/sign-up form.
  const [resetView, setResetView] = useState<"closed" | "form" | "sent">(
    "closed",
  );
  const [offerReset, setOfferReset] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const errorRef = useRef<HTMLDivElement>(null);
  // The error stands above the fields, the button below them: on a short phone
  // the guest would press it and see nothing happen.
  useEffect(() => {
    if (error) errorRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [error]);
  const formRef = useRef<HTMLFormElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);

  // Form state
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [name, setName] = useState("");

  // Update mode when defaultMode changes
  useEffect(() => {
    setMode(defaultMode);
    setResetView("closed");
  }, [defaultMode]);

  const clearNativeValidity = useCallback(() => {
    const form = formRef.current;
    if (!form) return;
    for (const el of Array.from(form.querySelectorAll("input"))) {
      el.setCustomValidity("");
    }
  }, []);

  // Mode switches (tab or defaultMode) must drop leftover constraint state so
  // an empty sign-in submit cannot paint a native bubble on unused signup fields.
  useEffect(() => {
    setError("");
    setOfferReset(false);
    clearNativeValidity();
  }, [mode, clearNativeValidity]);

  const t = useCallback(
    (key: string): string => {
      return guestT(`customerAuth.${mode}.${key}`);
    },
    [guestT, mode],
  );

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");

    const normalizedEmail = email.trim().toLowerCase();
    const trimmedName = name.trim();
    if (mode === "register" && trimmedName.length === 0) {
      setError(t("nameRequired"));
      return;
    }
    if (!normalizedEmail) {
      setError(guestT("customerAuth.validation.emailRequired"));
      emailRef.current?.focus();
      return;
    }
    if (!isValidEmail(normalizedEmail)) {
      setError(guestT("customerAuth.validation.emailInvalid"));
      emailRef.current?.focus();
      return;
    }
    if (password.length === 0) {
      setError(guestT("customerAuth.validation.passwordRequired"));
      passwordRef.current?.focus();
      return;
    }
    if (mode === "register" && password.length < 8) {
      setError(t("passwordPlaceholder"));
      passwordRef.current?.focus();
      return;
    }
    if (mode === "register" && isPasswordTooLong(password)) {
      setError(guestT("customerAuth.validation.passwordTooLong"));
      passwordRef.current?.focus();
      return;
    }

    setLoading(true);
    setOfferReset(false);
    try {
      const resultCustomer =
        mode === "register"
          ? await register(normalizedEmail, password, trimmedName)
          : await login(normalizedEmail, password);

      if (onSuccess) {
        await onSuccess(resultCustomer.id, resultCustomer);
      }

      onClose();
    } catch (err: unknown) {
      const { code } = guestPaymentErrorInfo(err);
      if (code === "AUTH_INVALID_CREDENTIALS") {
        await loadApiErrorCatalog(currentLanguage);
        setError(translateApiError({ code }, currentLanguage));
      } else {
        // Use guestT (full key paths) — local `t` prefixes customerAuth.${mode}.
        setError(guestPaymentToastMessage(err, guestT) || t("errorOccurred"));
      }
      setOfferReset(mode === "register");
    } finally {
      setLoading(false);
    }
  };

  const openReset = () => {
    setError("");
    setPassword("");
    setResetView("form");
  };

  const backToLogin = () => {
    setError("");
    setMode("login");
    setResetView("closed");
  };

  const handleResetRequest = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    const normalizedEmail = email.trim().toLowerCase();
    if (!isValidEmail(normalizedEmail)) {
      setError(
        guestT(
          normalizedEmail
            ? "customerAuth.validation.emailInvalid"
            : "customerAuth.validation.emailRequired",
        ),
      );
      emailRef.current?.focus();
      return;
    }
    setLoading(true);
    try {
      await crmAPI.requestPasswordReset(normalizedEmail, currentLanguage);
      setResetView("sent");
    } catch (err: unknown) {
      setError(guestPaymentToastMessage(err, guestT) || t("errorOccurred"));
    } finally {
      setLoading(false);
    }
  };

  const switchMode = () => {
    setMode(mode === "login" ? "register" : "login");
    setError("");
    clearNativeValidity();
  };

  const resetAndClose = () => {
    setEmail("");
    setPassword("");
    setName("");
    setError("");
    setMode(defaultMode);
    setResetView("closed");
    setOfferReset(false);
    onClose();
  };

  return (
    <Modal
      isOpen={isOpen}
      scrollBehavior="outside"
      onClose={resetAndClose}
      size="md"
      classNames={{
        base: "bg-white",
        backdrop: "bg-black/50 backdrop-blur-sm",
      }}
    >
      <ModalContent>
        {resetView !== "closed" ? (
          <form noValidate onSubmit={handleResetRequest}>
            <ModalHeader className="flex flex-col gap-1">
              <h2 className="text-2xl font-light text-gray-900 tracking-wide">
                {guestT("customerAuth.forgot.title")}
              </h2>
              {resetView === "form" && (
                <p className="text-sm text-gray-600 font-light">
                  {guestT(
                    emailOff
                      ? "customerAuth.forgot.emailOff"
                      : "customerAuth.forgot.subtitle",
                  )}
                </p>
              )}
            </ModalHeader>
            <ModalBody className="space-y-4">
              {error && (
                <div
                  ref={errorRef}
                  role="alert"
                  className="p-3 bg-red-50 rounded-lg border border-red-200"
                >
                  <p className="text-sm text-red-600">{error}</p>
                </div>
              )}
              {resetView === "sent" ? (
                <p role="status" className="text-sm text-gray-700">
                  {guestT(
                    emailOff
                      ? "customerAuth.forgot.sentEmailOff"
                      : "customerAuth.forgot.sent",
                  )}
                </p>
              ) : (
                <Input
                  ref={emailRef}
                  key="email-forgot"
                  type="email"
                  dir="ltr"
                  label={guestT("customerAuth.login.email")}
                  placeholder={guestT("customerAuth.login.emailPlaceholder")}
                  value={email}
                  onValueChange={setEmail}
                  autoComplete="email"
                  startContent={<Mail size={16} className="text-gray-400" />}
                  aria-required="true"
                  classNames={{ input: "font-light", label: "font-light" }}
                />
              )}
            </ModalBody>
            <ModalFooter>
              <Button variant="light" onPress={backToLogin}>
                {guestT("customerAuth.forgot.backToLogin")}
              </Button>
              {resetView === "form" && (
                <Button
                  type="submit"
                  className="bg-brand text-white font-medium hover:bg-brand-dark"
                  isLoading={loading}
                >
                  {guestT("customerAuth.forgot.button")}
                </Button>
              )}
            </ModalFooter>
          </form>
        ) : (
        <form ref={formRef} noValidate onSubmit={handleSubmit}>
          <ModalHeader className="flex flex-col gap-1">
            <h2 className="text-2xl font-light text-gray-900 tracking-wide">
              {t("title")}
            </h2>
            <p className="text-sm text-gray-600 font-light">{t("subtitle")}</p>
          </ModalHeader>

          <ModalBody className="space-y-4">
            <GuestDemoPersonalDataNotice />
            {/* Show business name if provided */}
            {businessName && mode === "register" && (
              <div className="p-3 bg-green-50 rounded-lg border border-green-200">
                <p className="text-sm text-green-800">
                  {t("joinRewards")} <strong>{businessName}</strong>
                </p>
              </div>
            )}

            {/* Error message */}
            {error && (
              <div
                ref={errorRef}
                role="alert"
                className="p-3 bg-red-50 rounded-lg border border-red-200"
              >
                <p className="text-sm text-red-600">{error}</p>
              </div>
            )}

            {/* Name field (register only) */}
            {mode === "register" && (
              <Input
                label={t("name")}
                placeholder={t("namePlaceholder")}
                value={name}
                onValueChange={setName}
                autoComplete="name"
                startContent={<User size={16} className="text-gray-400" />}
                aria-required="true"
                classNames={{
                  input: "font-light",
                  label: "font-light",
                }}
              />
            )}

            {/* Email field */}
            <Input
              ref={emailRef}
              key={`email-${mode}`}
              type="email"
              dir="ltr"
              label={t("email")}
              placeholder={t("emailPlaceholder")}
              value={email}
              onValueChange={setEmail}
              autoComplete="email"
              startContent={<Mail size={16} className="text-gray-400" />}
              aria-required="true"
              classNames={{
                input: "font-light",
                label: "font-light",
              }}
            />

            {/* Password field */}
            <PasswordField
              key={`password-${mode}`}
              label={t("password")}
              placeholder={t("passwordPlaceholder")}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              autoComplete={
                mode === "register" ? "new-password" : "current-password"
              }
              showLabel={t("showPassword")}
              hideLabel={t("hidePassword")}
              inputRef={passwordRef}
              required={false}
              minimumLength={mode === "register" ? 8 : undefined}
              minimumLengthLabel={
                mode === "register" ? t("passwordPlaceholder") : undefined
              }
            />

            {mode === "login" && (
              <button
                type="button"
                onClick={openReset}
                className="self-start text-sm text-gray-900 font-medium hover:underline"
              >
                {t("forgotPassword")}
              </button>
            )}
            {mode === "register" && offerReset && (
              <button
                type="button"
                onClick={openReset}
                className="self-start text-start text-sm text-gray-900 font-medium hover:underline"
              >
                {guestT("customerAuth.forgot.registerHint")}
              </button>
            )}

            <Divider />

            {/* Switch mode link */}
            <div className="text-center text-sm">
              <span className="text-gray-600">
                {mode === "login" ? t("noAccount") : t("hasAccount")}{" "}
              </span>
              <button
                type="button"
                onClick={switchMode}
                className="text-gray-900 font-medium hover:underline"
              >
                {mode === "login" ? t("register") : t("login")}
              </button>
            </div>
          </ModalBody>

          <ModalFooter>
            <Button variant="light" onPress={resetAndClose}>
              {t("cancel")}
            </Button>
            <Button
              type="submit"
              className="bg-brand text-white font-medium hover:bg-brand-dark"
              isLoading={loading}
            >
              {loading
                ? t(mode === "register" ? "creating" : "signingIn")
                : t("button")}
            </Button>
          </ModalFooter>
        </form>
        )}
      </ModalContent>
    </Modal>
  );
}
