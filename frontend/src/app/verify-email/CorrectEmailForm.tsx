"use client";

import { useRef, useState } from "react";
import Link from "next/link";
import { Button } from "@nextui-org/react";
import { Mail } from "lucide-react";
import { authAPI } from "@/api/auth";
import PasswordField from "@/components/auth/PasswordField";
import { AccessibleInput } from "@/components/ui/AccessibleInput";
import { isValidEmail } from "@/lib/fieldValidation";
import { rememberCorrectedEmail } from "@/lib/verificationEmail";
import { getApiErrorStatus } from "@/utils/apiError";

const ERROR_BY_STATUS: Record<number, string> = {
  401: "wrongPassword",
  409: "notNeeded",
  429: "tooManyTries",
};

/** Sends the confirmation link of a mistyped sign-up to the right address. */
export function CorrectEmailForm({
  accountEmail,
  initialEmail,
  t,
  onSent,
  onCancel,
}: {
  /** The address the account was created with. */
  accountEmail: string;
  initialEmail: string;
  t: (key: string) => string;
  onSent: (email: string) => void;
  onCancel: () => void;
}) {
  const [email, setEmail] = useState(initialEmail);
  const [password, setPassword] = useState("");
  const [errors, setErrors] = useState<{
    email?: string;
    password?: string;
    form?: string;
  }>({});
  const [sending, setSending] = useState(false);
  const emailRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (sending) return;
    const badEmail = !isValidEmail(email);
    setErrors({
      email: badEmail ? "emailInvalid" : undefined,
      password: password ? undefined : "passwordRequired",
    });
    if (badEmail) return emailRef.current?.focus();
    if (!password) return passwordRef.current?.focus();

    setSending(true);
    try {
      await authAPI.correctEmail(accountEmail, password, email.trim());
      rememberCorrectedEmail(email);
      onSent(email.trim());
    } catch (error) {
      const key = ERROR_BY_STATUS[getApiErrorStatus(error) ?? 0] ?? "failed";
      if (key === "wrongPassword") {
        setErrors({ password: key });
        passwordRef.current?.focus();
      } else {
        setErrors({ form: key });
      }
      setSending(false);
    }
  };

  const message = (key?: string) => (key ? t(`correct.${key}`) : undefined);

  return (
    <form
      onSubmit={submit}
      noValidate
      className="mx-auto max-w-md space-y-4 text-left"
    >
      <AccessibleInput
        ref={emailRef}
        type="email"
        autoComplete="email"
        autoFocus
        label={t("correct.emailLabel")}
        placeholder={t("resend.emailPlaceholder")}
        value={email}
        onChange={(event) => {
          setEmail(event.target.value);
          setErrors({});
        }}
        isInvalid={Boolean(errors.email)}
        errorMessage={message(errors.email)}
        startContent={<Mail className="h-5 w-5 text-ink-400" />}
        classNames={{
          inputWrapper: "border-2 border-warm-200 bg-white",
        }}
      />
      <PasswordField
        inputRef={passwordRef}
        autoComplete="current-password"
        label={t("correct.passwordLabel")}
        placeholder={t("correct.passwordHint")}
        showLabel={t("correct.showPassword")}
        hideLabel={t("correct.hidePassword")}
        value={password}
        onChange={(event) => {
          setPassword(event.target.value);
          setErrors({});
        }}
        isInvalid={Boolean(errors.password)}
        errorMessage={message(errors.password)}
      />
      {errors.form && (
        <p role="alert" className="text-sm text-rose-700">
          {message(errors.form)}{" "}
          {errors.form === "notNeeded" && (
            <Link
              href="/dashboard?auth=signin"
              className="font-medium underline"
            >
              {t("actions.goToSignIn")}
            </Link>
          )}
        </p>
      )}
      <Button
        type="submit"
        size="lg"
        className="w-full rounded-full bg-brand font-semibold text-white hover:bg-brand-dark"
        isLoading={sending}
      >
        {t("correct.submit")}
      </Button>
      <Button
        variant="light"
        radius="full"
        className="min-h-11 w-full font-medium text-ink-700"
        isDisabled={sending}
        onPress={onCancel}
      >
        {t("correct.cancel")}
      </Button>
    </form>
  );
}
