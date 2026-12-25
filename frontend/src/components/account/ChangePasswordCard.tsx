"use client";

import { useEffect, useRef, useState } from "react";
import { Button, Card, CardBody } from "@nextui-org/react";
import { KeyRound } from "lucide-react";

import { authAPI } from "@/api/auth";
import PasswordField from "@/components/auth/PasswordField";
import { btnPrimaryNextUI } from "@/components/ui/buttonStyles";
import { isPasswordTooLong } from "@/lib/fieldValidation";
import {
  getApiErrorCode,
  getApiErrorData,
  getApiErrorStatus,
} from "@/utils/apiError";

type FieldErrors = { current?: string; next?: string };

/** Which message a refused change gets, and whether it belongs to a field. */
function refusal(err: unknown): { field?: keyof FieldErrors; key: string } {
  const reason = (
    getApiErrorData(err) as { params?: { reason?: string } } | undefined
  )?.params?.reason;
  if (reason === "current_password_wrong")
    return { field: "current", key: "currentWrong" };
  if (reason === "admin_password") return { field: "next", key: "weakAdmin" };
  if (getApiErrorCode(err) === "VALIDATION_WEAK_PASSWORD")
    return { field: "next", key: "weak" };
  if (getApiErrorCode(err) === "sign_out_partial")
    return { key: "signOutPartial" };
  if (getApiErrorStatus(err) === 429) return { key: "tooMany" };
  // No answer: the server may have changed it all the same.
  if (getApiErrorStatus(err) === undefined) return { key: "unknown" };
  return { key: "failed" };
}

/**
 * "Change password" for an account that has one. Accounts that only use Google
 * or a wallet see nothing. Changing it signs out every other device.
 */
export function ChangePasswordCard({
  email,
  t,
}: {
  email: string;
  t: (key: string) => string;
}) {
  const [hasPassword, setHasPassword] = useState(false);
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [errors, setErrors] = useState<FieldErrors>({});
  const [saving, setSaving] = useState(false);
  const [banner, setBanner] = useState<{ ok: boolean; text: string } | null>(
    null,
  );
  const currentRef = useRef<HTMLInputElement>(null);
  const nextRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let alive = true;
    authAPI
      .getAuthMethods()
      .then(({ methods }) => {
        if (alive) setHasPassword(methods.some((m) => m.has_password));
      })
      .catch((err) => {
        console.error("[ChangePasswordCard] sign-in methods failed", err);
      });
    return () => {
      alive = false;
    };
  }, []);

  if (!hasPassword) return null;

  const showErrors = (found: FieldErrors) => {
    setErrors(found);
    if (found.current) currentRef.current?.focus();
    else if (found.next) nextRef.current?.focus();
  };

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (saving) return;
    setBanner(null);
    const found: FieldErrors = {};
    if (!current) found.current = t("password.currentRequired");
    if (next.length < 8) found.next = t("password.weak");
    else if (isPasswordTooLong(next)) found.next = t("password.tooLong");
    showErrors(found);
    if (found.current || found.next) return;

    setSaving(true);
    try {
      await authAPI.changePassword(current, next);
      setCurrent("");
      setNext("");
      setBanner({ ok: true, text: t("password.success") });
    } catch (err) {
      const { field, key } = refusal(err);
      const text = t(`password.${key}`);
      if (field) {
        showErrors({ [field]: text });
      } else {
        // The new password is already in place: the old one is useless.
        if (key === "signOutPartial") {
          setCurrent("");
          setNext("");
        }
        setBanner({ ok: false, text });
      }
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card className="mb-10 border border-ink-300 shadow-sm">
      <CardBody className="p-6">
        <div className="mb-2 flex items-center gap-3">
          <KeyRound className="h-5 w-5 text-ink-700" aria-hidden="true" />
          <h2 className="text-base font-semibold text-ink-900">
            {t("password.title")}
          </h2>
        </div>
        <p className="mb-4 text-sm text-ink-600">{t("password.description")}</p>
        <form
          noValidate
          onSubmit={(event) => void submit(event)}
          className="max-w-md space-y-4"
        >
          {/* Lets a password manager update the right entry. */}
          <input
            type="email"
            autoComplete="username"
            value={email}
            readOnly
            hidden
          />
          <PasswordField
            label={t("password.current")}
            value={current}
            onChange={(e) => {
              setCurrent(e.target.value);
              setErrors((prev) => ({ ...prev, current: undefined }));
            }}
            autoComplete="current-password"
            showLabel={t("password.show")}
            hideLabel={t("password.hide")}
            inputRef={currentRef}
            isInvalid={Boolean(errors.current)}
            errorMessage={errors.current}
          />
          <PasswordField
            label={t("password.new")}
            value={next}
            onChange={(e) => {
              setNext(e.target.value);
              setErrors((prev) => ({ ...prev, next: undefined }));
            }}
            autoComplete="new-password"
            showLabel={t("password.show")}
            hideLabel={t("password.hide")}
            inputRef={nextRef}
            isInvalid={Boolean(errors.next)}
            errorMessage={errors.next}
            minimumLength={8}
            minimumLengthLabel={t("password.requirement")}
          />
          <Button
            type="submit"
            radius="full"
            isLoading={saving}
            className={`min-h-11 ${btnPrimaryNextUI}`}
          >
            {t("password.submit")}
          </Button>
          {banner ? (
            <p
              role={banner.ok ? "status" : "alert"}
              className={`text-sm ${banner.ok ? "text-emerald-700" : "text-rose-700"}`}
            >
              {banner.text}
            </p>
          ) : null}
        </form>
      </CardBody>
    </Card>
  );
}
