"use client";

import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Spinner, Input, Button } from "@nextui-org/react";
import { Mail } from "lucide-react";
import { authAPI } from "@/api/auth";
import { getMyBusinesses } from "@/api/business";
import { readCorrectedEmail, readVerificationEmail } from "@/lib/verificationEmail";
import { brandLinks } from "@/config/brand";
import { getSearchParam } from "@/utils/nextRouteParams";
import { getApiErrorCode, getApiErrorStatus, isApiNetworkError } from "@/utils/apiError";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import { useAuth } from "@/providers/HybridAuthProvider";
import { RouteLoadingFallback } from "@/components/ui/AsyncState";
import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";
import { useResendCooldown } from "@/components/auth/useResendCooldown";
import { CorrectEmailForm } from "./CorrectEmailForm";

type Status =
  | "loading"
  | "inbox"
  | "success"
  | "alreadyVerified"
  | "error"
  | "unreachable"
  | "tooManyTries";

const primaryLink =
  "inline-flex min-h-11 items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-brand-dark focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand focus-visible:ring-offset-2";
const quietLink =
  "inline-flex min-h-11 items-center justify-center rounded-md px-2 text-sm font-medium text-ink-700 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand";

/** True when a signed-in account still has no restaurant of its own. */
async function hasNoRestaurant(): Promise<boolean> {
  try {
    const venues = await getMyBusinesses();
    return !venues.some((venue) => !venue.is_demo);
  } catch {
    // Unknown: the dashboard works for both.
    return false;
  }
}

function VerifyEmailPageInner() {
  const { locale } = useSimpleLocale();
  const { refreshSession } = useAuth();
  // A new identity must not run the effect again: a link works only once.
  const refreshSessionRef = useRef(refreshSession);
  refreshSessionRef.current = refreshSession;

  const t = useCallback(
    (key: string): string => {
      const result = getTranslation(`verifyEmail.${key}`, locale);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  const searchParams = useSearchParams();
  const token = getSearchParam(searchParams, "token") || "";
  const [status, setStatus] = useState<Status>("loading");
  // On a phone the banner would cover the button that sends the mail again.
  useSuppressCookieBanner(status === "inbox");
  const [attempt, setAttempt] = useState(0);
  const [needsRestaurant, setNeedsRestaurant] = useState(false);
  // The address sign-up mailed the link to. Never read from the URL.
  const [sentTo, setSentTo] = useState("");
  // The address it was corrected to. The account stays under `sentTo` until
  // the new link is opened, so asking again needs the password once more.
  const [correctedTo, setCorrectedTo] = useState("");
  const [correcting, setCorrecting] = useState(false);
  const [resendEmail, setResendEmail] = useState("");
  const [resendStatus, setResendStatus] = useState<"idle" | "submitting" | "sent" | "failed">("idle");
  const { secondsLeft, start: startCooldown } = useResendCooldown();

  useEffect(() => {
    let cancelled = false;

    async function runVerification() {
      if (!token) {
        // Sign-up sends people here before they open the mail, so there is
        // nothing to verify yet and nothing went wrong.
        const email = readVerificationEmail();
        setSentTo(email);
        setCorrectedTo(email && readCorrectedEmail());
        setResendEmail((current) => current || email);
        if (email) startCooldown();
        setStatus("inbox");
        return;
      }

      try {
        const response = await authAPI.verifyEmail(token);
        if (cancelled) return;
        // The provider caches emailVerified from init. Refreshing it clears the
        // "verify your email" banner and picks up the session the link opened.
        const signedIn = (await refreshSessionRef.current()) === true;
        const setUpNext = signedIn && (await hasNoRestaurant());
        if (cancelled) return;
        setNeedsRestaurant(setUpNext);
        setStatus(
          response.already_verified && !signedIn ? "alreadyVerified" : "success",
        );
      } catch (error) {
        if (cancelled) return;
        const httpStatus = getApiErrorStatus(error) ?? 0;
        // Only the last case means that the link itself is no good.
        setStatus(
          getApiErrorCode(error) === "already_verified"
            ? "alreadyVerified"
            : httpStatus === 429
              ? "tooManyTries"
              : isApiNetworkError(error) ||
                  httpStatus === 408 ||
                  httpStatus >= 500
                ? "unreachable"
                : "error",
        );
      }
    }

    void runVerification();

    return () => {
      cancelled = true;
    };
  }, [token, startCooldown, attempt]);

  const handleResend = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (resendStatus === "submitting") return;
    setResendStatus("submitting");
    try {
      await authAPI.resendVerification(resendEmail);
      setResendStatus("sent");
      startCooldown();
    } catch {
      // The server answers 200 whether or not the account exists, so an error
      // means the request itself failed (offline, rate limited).
      setResendStatus("failed");
    }
  };

  const copyKey = status === "alreadyVerified" ? "success" : status;
  const canRetry = status === "unreachable" || status === "tooManyTries";
  const labelKey = canRetry ? "error" : copyKey;
  const body = {
    loading: t("messages.verifying"),
    inbox: correctedTo
      ? t("messages.inboxCorrected").replace("{{email}}", correctedTo)
      : sentTo
        ? t("messages.inboxSentTo").replace("{{email}}", sentTo)
        : t("messages.inbox"),
    success: t("messages.successDefault"),
    alreadyVerified: t("messages.alreadyVerified"),
    error: t("messages.failed"),
    unreachable: t("messages.unreachable"),
    tooManyTries: t("messages.tooManyTries"),
  }[status];

  const resendFailed = resendStatus === "failed" && (
    <p role="alert" className="text-sm text-rose-700">
      {t("resend.error")}
    </p>
  );
  const resendSent = resendStatus === "sent" && (
    <p role="status" className="text-sm text-ink-700">
      {t("resend.sent")}
    </p>
  );

  return (
    <main className="min-h-screen flex flex-col justify-center items-center bg-warm-50 px-6">
      <div className="max-w-lg w-full text-center">
        <p className="text-label uppercase text-ink-500 mb-3">
          {t(`labels.${labelKey}`)}
        </p>
        <h1 className="font-title text-display-md text-ink-950 mb-4">
          {t(`headings.${copyKey}`)}
        </h1>
        {/* Announced: the outcome, and the new address after a correction. */}
        <p
          aria-live="polite"
          className="text-body text-ink-600 mb-8 [overflow-wrap:anywhere]"
        >
          {body}
        </p>

        {status === "loading" && (
          <div className="flex justify-center py-2">
            <Spinner color="current" className="text-brand" />
          </div>
        )}

        {status === "success" &&
          (needsRestaurant ? (
            <Link href="/business/register" className={primaryLink}>
              {t("actions.setUpRestaurant")}
            </Link>
          ) : (
            <Link href="/dashboard" className={primaryLink}>
              {t("actions.continueToDashboard")}
            </Link>
          ))}

        {status === "alreadyVerified" && (
          <Link href="/dashboard?auth=signin" className={primaryLink}>
            {t("actions.goToSignIn")}
          </Link>
        )}

        {canRetry && (
          <Button
            className="min-h-11 rounded-full bg-brand px-6 font-semibold text-white hover:bg-brand-dark"
            onPress={() => {
              setStatus("loading");
              setAttempt((count) => count + 1);
            }}
          >
            {t("actions.tryAgain")}
          </Button>
        )}

        {status === "inbox" && sentTo && correcting && (
          <CorrectEmailForm
            accountEmail={sentTo}
            initialEmail={correctedTo || sentTo}
            t={t}
            onCancel={() => setCorrecting(false)}
            onSent={(email) => {
              setCorrectedTo(email);
              setCorrecting(false);
              setResendStatus("idle");
              startCooldown();
            }}
          />
        )}

        {status === "inbox" && sentTo && !correcting && (
          <div className="flex flex-col items-center gap-3">
            {resendSent}
            {resendFailed}
            <p className="text-sm text-ink-600">
              {secondsLeft > 0
                ? t("resend.nothingYetWait").replace(
                    "{{seconds}}",
                    String(secondsLeft),
                  )
                : t("resend.nothingYet")}
            </p>
            {secondsLeft === 0 && (
              <Button
                variant="bordered"
                radius="full"
                className="min-h-11 border-warm-300 bg-white font-medium text-ink-700 hover:bg-warm-100"
                isLoading={resendStatus === "submitting"}
                onPress={() =>
                  correctedTo ? setCorrecting(true) : void handleResend()
                }
              >
                {t("resend.sendAgain")}
              </Button>
            )}
            <button
              type="button"
              className={quietLink}
              onClick={() => setCorrecting(true)}
            >
              {t("actions.wrongAddress")}
            </button>
          </div>
        )}

        {(status === "error" || (status === "inbox" && !sentTo)) && (
          <div className="max-w-md mx-auto text-left">
            {resendStatus === "sent" ? (
              <div className="text-center">{resendSent}</div>
            ) : (
              <form onSubmit={handleResend} className="space-y-3">
                <Input
                  type="email"
                  autoComplete="email"
                  label={t("resend.emailLabel")}
                  labelPlacement="outside"
                  placeholder={t("resend.emailPlaceholder")}
                  value={resendEmail}
                  onChange={(e) => setResendEmail(e.target.value)}
                  startContent={<Mail className="w-5 h-5 text-ink-400" />}
                  classNames={{
                    inputWrapper:
                      "border-2 border-ink-200 hover:border-ink-300 bg-white",
                    label: "text-sm font-medium text-ink-700",
                  }}
                  required
                />
                {resendFailed}
                <Button
                  type="submit"
                  className="w-full rounded-full bg-brand text-white font-semibold hover:bg-brand-dark transition-colors"
                  size="lg"
                  isLoading={resendStatus === "submitting"}
                >
                  {t("resend.submit")}
                </Button>
              </form>
            )}
            <div className="mt-4 flex flex-wrap justify-center gap-x-4">
              <Link href="/dashboard?auth=signin" className={quietLink}>
                {t("actions.goToSignIn")}
              </Link>
              {status === "error" && brandLinks.contactEmail && (
                <a
                  href={`mailto:${brandLinks.contactEmail}`}
                  className={quietLink}
                >
                  {t("actions.contactSupport")}
                </a>
              )}
            </div>
          </div>
        )}
      </div>
    </main>
  );
}

export default function VerifyEmailClient() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <VerifyEmailPageInner />
    </Suspense>
  );
}
