"use client";

import { Suspense, useRef, useState } from "react";
import type { ReactNode } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Button } from "@nextui-org/react";
import { crmAPI } from "@/api/crm";
import PasswordField from "@/components/auth/PasswordField";
import { RouteLoadingFallback } from "@/components/ui/AsyncState";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import { isPasswordTooLong } from "@/lib/fieldValidation";
import { getApiErrorCode, getApiErrorStatus } from "@/utils/apiError";
import { getSearchParam } from "@/utils/nextRouteParams";

function Shell({ children }: { children: ReactNode }) {
  return (
    <main
      id="main-content"
      tabIndex={-1}
      className="min-h-screen flex flex-col justify-center items-center bg-warm-50 px-6 py-10"
    >
      {children}
    </main>
  );
}

function Notice({ title, body }: { title: string; body: string }) {
  const { t } = useGuestTranslation();
  return (
    <Shell>
      <div role="status" className="max-w-lg w-full text-center">
        <h1 className="font-title text-4xl md:text-5xl text-ink-950 mb-4">
          {title}
        </h1>
        <p className="text-body text-ink-600 mb-8">{body}</p>
        <Link
          href="/"
          className="inline-flex items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-brand-dark"
        >
          {t("customerAuth.reset.home")}
        </Link>
      </div>
    </Shell>
  );
}

function GuestResetPasswordInner() {
  const { t } = useGuestTranslation();
  const token = getSearchParam(useSearchParams(), "token") || "";
  const [password, setPassword] = useState("");
  const [passwordError, setPasswordError] = useState("");
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [outcome, setOutcome] = useState<
    "form" | "invalid" | "done" | "signOutPartial"
  >(token ? "form" : "invalid");
  const passwordRef = useRef<HTMLInputElement>(null);

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    const invalid =
      password.length < 8
        ? t("customerAuth.register.passwordPlaceholder")
        : isPasswordTooLong(password)
          ? t("customerAuth.validation.passwordTooLong")
          : "";
    setPasswordError(invalid);
    if (invalid) {
      passwordRef.current?.focus();
      return;
    }
    setSubmitting(true);
    try {
      await crmAPI.resetPassword(token, password);
      setOutcome("done");
    } catch (err: unknown) {
      if (getApiErrorCode(err) === "sign_out_partial") {
        setOutcome("signOutPartial");
      } else if (getApiErrorStatus(err) === 400) {
        // The length was checked above, so a 400 means the link is spent.
        setOutcome("invalid");
      } else {
        setError(t("customerAuth.login.errorOccurred"));
      }
    } finally {
      setSubmitting(false);
    }
  };

  if (outcome === "invalid") {
    return (
      <Notice
        title={t("customerAuth.reset.invalidTitle")}
        body={t("customerAuth.reset.invalidBody")}
      />
    );
  }
  if (outcome === "done" || outcome === "signOutPartial") {
    return (
      <Notice
        title={t("customerAuth.reset.doneTitle")}
        body={t(
          outcome === "done"
            ? "customerAuth.reset.doneBody"
            : "customerAuth.reset.signOutPartial",
        )}
      />
    );
  }

  return (
    <Shell>
      <div className="max-w-md w-full">
        <div className="mb-8 text-center">
          <h1 className="font-title text-4xl md:text-5xl text-ink-950 mb-4">
            {t("customerAuth.reset.title")}
          </h1>
          <p className="text-body text-ink-600">
            {t("customerAuth.reset.subtitle")}
          </p>
        </div>
        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          {error && (
            <div
              role="alert"
              className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800"
            >
              {error}
            </div>
          )}
          <PasswordField
            inputRef={passwordRef}
            autoComplete="new-password"
            label={t("customerAuth.reset.newPassword")}
            value={password}
            onChange={(event) => {
              setPassword(event.target.value);
              setPasswordError("");
              setError("");
            }}
            showLabel={t("customerAuth.login.showPassword")}
            hideLabel={t("customerAuth.login.hidePassword")}
            minimumLength={8}
            minimumLengthLabel={t("customerAuth.register.passwordPlaceholder")}
            isInvalid={Boolean(passwordError)}
            errorMessage={passwordError}
          />
          <Button
            type="submit"
            className="w-full rounded-full bg-brand text-white font-semibold hover:bg-brand-dark transition-colors"
            size="lg"
            isLoading={submitting}
          >
            {t("customerAuth.reset.button")}
          </Button>
        </form>
      </div>
    </Shell>
  );
}

export default function GuestResetPasswordClient() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <GuestResetPasswordInner />
    </Suspense>
  );
}
