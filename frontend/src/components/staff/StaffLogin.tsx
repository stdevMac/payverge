"use client";

import React, { useState, useEffect, useRef } from "react";
import { Card, CardBody, Button, Divider } from "@nextui-org/react";
import { AccessibleInput } from "@/components/ui/AccessibleInput";
import { Mail, Key, ArrowRight, Users } from "lucide-react";
import { toast } from "react-hot-toast";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import * as StaffAPI from "../../api/staff";
import { setStaffData } from "@/utils/staffAuth";
import { getApiErrorCode } from "@/utils/apiError";
import { isSafeRedirectUrl } from "@/utils/safeRedirect";
import { useApiErrorMessage } from "@/i18n/useApiErrorMessage";
import { useInstance } from "@/hooks/useInstance";
import { GoogleG } from "@/components/legal-brand-icons/GoogleG";

/** The one-time sign-in link token in the address bar, or null. */
export const readSignInLinkToken = (): string | null =>
  typeof window === "undefined"
    ? null
    : new URLSearchParams(window.location.hash.slice(1)).get("staff_sign_in");

interface StaffLoginProps {
  onLoginSuccess?: (staffData: any) => void;
  /** Called when a sign-in link starts or stops waiting for the person. */
  onSignInLinkPendingChange?: (pending: boolean) => void;
  isModal?: boolean;
}

export default function StaffLogin({
  onLoginSuccess,
  onSignInLinkPendingChange,
  isModal = false,
}: StaffLoginProps) {
  const { locale } = useSimpleLocale();
  const localizeError = useApiErrorMessage();
  // With email off no code can arrive, so the code form is not offered: staff
  // use Google when it is set up, or a sign-in link from the owner or a manager.
  const instance = useInstance();
  const emailOff = instance.isOff("email");
  // No Google button when the instance has no Google OAuth client.
  const showGoogle = !instance.isOff("google_oauth");
  const [currentLocale, setCurrentLocale] = useState(locale);
  const [step, setStep] = useState<"email" | "code" | "membership" | "link">(
    "email",
  );
  const emailRef = useRef<HTMLInputElement>(null);
  const codeRef = useRef<HTMLInputElement>(null);
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [loading, setLoading] = useState(false);
  const [codeLoading, setCodeLoading] = useState(false);
  const [googleLoading, setGoogleLoading] = useState(false);
  const [resendLoading, setResendLoading] = useState(false);
  const [resendCooldown, setResendCooldown] = useState(0);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string | null>>(
    {},
  );
  const [linkToken, setLinkToken] = useState("");
  const [linkSpent, setLinkSpent] = useState(false);
  const [selectionToken, setSelectionToken] = useState("");
  const [memberships, setMemberships] = useState<
    StaffAPI.StaffMembershipChoice[]
  >([]);

  const RESEND_COOLDOWN_SECONDS = 30;

  // Update translations when locale changes
  useEffect(() => {
    setCurrentLocale(locale);
  }, [locale]);

  // Google OAuth cannot choose a business for a multi-membership identity.
  // The backend returns the existing short-lived signed selection proof and
  // display-only membership choices in a URL fragment (never a query string).
  // Consume and remove it immediately, then use the same scoped exchange as the
  // email-code flow when the user chooses a business.
  useEffect(() => {
    if (typeof window === "undefined" || !window.location.hash) return;
    const fragment = new URLSearchParams(window.location.hash.slice(1));
    const raw = fragment.get("staff_membership_selection");
    if (!raw) return;

    window.history.replaceState(
      {},
      document.title,
      window.location.pathname + window.location.search,
    );
    try {
      const payload = JSON.parse(raw) as {
        selection_token?: unknown;
        memberships?: unknown;
      };
      if (
        typeof payload.selection_token !== "string" ||
        payload.selection_token.length === 0 ||
        !Array.isArray(payload.memberships) ||
        payload.memberships.length < 2 ||
        !payload.memberships.every(
          (membership) =>
            membership !== null &&
            typeof membership === "object" &&
            typeof (membership as StaffAPI.StaffMembershipChoice)
              .business_id === "number" &&
            typeof (membership as StaffAPI.StaffMembershipChoice)
              .business_name === "string" &&
            typeof (membership as StaffAPI.StaffMembershipChoice).role ===
              "string",
        )
      ) {
        return;
      }
      setSelectionToken(payload.selection_token);
      setMemberships(payload.memberships as StaffAPI.StaffMembershipChoice[]);
      setStep("membership");
    } catch {
      // Malformed fragments grant no access and simply leave the normal login
      // entry point visible; the fragment has already been scrubbed.
    }
  }, []);

  // One-time link from the owner or a manager. The token is scrubbed from the
  // address bar at once and only used when the person presses the button, so a
  // chat app's link preview cannot spend it.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const readLink = () => {
      const token = readSignInLinkToken();
      if (!token) return;
      window.history.replaceState(
        {},
        document.title,
        window.location.pathname + window.location.search,
      );
      setLinkToken(token);
      setLinkSpent(false);
      setStep("link");
      onSignInLinkPendingChange?.(true);
    };
    readLink();
    window.addEventListener("hashchange", readLink);
    return () => window.removeEventListener("hashchange", readLink);
  }, [onSignInLinkPendingChange]);

  // Tick down the resend cooldown so the button shows "Resend in Ns".
  useEffect(() => {
    if (resendCooldown <= 0) return;
    const timer = setTimeout(() => setResendCooldown((s) => s - 1), 1000);
    return () => clearTimeout(timer);
  }, [resendCooldown]);

  // Translation helper
  const tString = (key: string): string => {
    const fullKey = `staffLogin.${key}`;
    const result = getTranslation(fullKey, currentLocale);
    return Array.isArray(result) ? result[0] || key : (result as string);
  };

  const noEmailSteps = [
    getTranslation("staffLogin.steps.email.stepsNoEmail", currentLocale),
  ].flat();

  const validateEmail = (email: string) => {
    if (!email.trim()) {
      return tString("validation.emailRequired");
    }
    const emailRegex = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
    if (!emailRegex.test(email)) {
      return tString("validation.emailInvalid");
    }
    return null;
  };

  const validateCode = (code: string) => {
    if (!code.trim()) {
      return tString("validation.codeRequired");
    }
    if (code.length !== 6 || !/^\d{6}$/.test(code)) {
      return tString("validation.codeInvalid");
    }
    return null;
  };

  // Request login code
  const handleRequestCode = async () => {
    const normalizedEmail = email.trim().toLowerCase();
    const emailError = validateEmail(normalizedEmail);
    if (emailError) {
      setFieldErrors((prev) => ({ ...prev, email: emailError }));
      emailRef.current?.focus();
      toast.error(emailError);
      return;
    }

    try {
      setLoading(true);
      setEmail(normalizedEmail);
      // Clear prior field errors so a successful send never leaves "Email is
      // required" / "invalid email" banners stacked under the code step.
      setFieldErrors({});
      await StaffAPI.requestLoginCode({ email: normalizedEmail });
      toast.success(
        tString("messages.emailSent").replace("{email}", normalizedEmail),
      );
      setResendCooldown(RESEND_COOLDOWN_SECONDS);
      setStep("code");
    } catch (error) {
      console.error("Error requesting login code:", error);
      toast.error(localizeError(error) || tString("messages.networkError"));
    } finally {
      setLoading(false);
    }
  };

  // Resend uses its own loading flag (so it doesn't couple to the initial
  // "Send code" spinner) and is throttled by a cooldown countdown.
  const handleResendCode = async () => {
    if (resendCooldown > 0 || resendLoading) return;
    const normalizedEmail = email.trim().toLowerCase();
    try {
      setResendLoading(true);
      await StaffAPI.requestLoginCode({ email: normalizedEmail });
      toast.success(
        tString("messages.emailSent").replace("{email}", normalizedEmail),
      );
      setResendCooldown(RESEND_COOLDOWN_SECONDS);
    } catch (error) {
      console.error("Error resending login code:", error);
      toast.error(localizeError(error) || tString("messages.networkError"));
    } finally {
      setResendLoading(false);
    }
  };

  // Verify login code
  const completeLogin = (data: StaffAPI.StaffLoginResponse) => {
    const staffData = {
      ...data.staff,
      is_active: true,
    };
    setStaffData(staffData);
    toast.success(tString("messages.loginSuccess"));
    onLoginSuccess?.(data.staff);
  };

  const handleRedeemLink = async () => {
    try {
      setCodeLoading(true);
      completeLogin(await StaffAPI.redeemStaffSignInLink(linkToken));
    } catch (error) {
      console.error("Error redeeming staff sign-in link:", error);
      if (getApiErrorCode(error) === "SIGN_IN_LINK_INVALID") {
        // Stays on the page: what to do next is right below it.
        setLinkSpent(true);
        handleBackToEmail();
      } else {
        toast.error(localizeError(error) || tString("messages.networkError"));
      }
    } finally {
      setCodeLoading(false);
    }
  };

  const handleVerifyCode = async () => {
    const codeError = validateCode(code);
    if (codeError) {
      setFieldErrors((prev) => ({ ...prev, code: codeError }));
      codeRef.current?.focus();
      toast.error(codeError);
      return;
    }

    try {
      setCodeLoading(true);
      const normalizedEmail = email.trim().toLowerCase();
      const normalizedCode = code.trim();
      const data = await StaffAPI.verifyLoginCode({
        email: normalizedEmail,
        code: normalizedCode,
      });

      if (StaffAPI.isMembershipSelectionResponse(data)) {
        setSelectionToken(data.selection_token);
        setMemberships(data.memberships);
        setStep("membership");
        return;
      }
      completeLogin(data);
    } catch (error) {
      console.error("Error verifying code:", error);
      const message = localizeError(error);
      const lower = message.toLowerCase();
      const mentionsInvalid =
        lower.includes("invalid") || lower.includes("inválid");
      const mentionsExpired =
        lower.includes("expired") || lower.includes("expir");
      // Prefer coded catalog messages; keep heuristics for uncoded English
      // backend strings (invalid vs expired login code).
      if (mentionsExpired && !mentionsInvalid) {
        toast.error(tString("messages.codeExpired"));
        setStep("email");
        setCode("");
      } else if (mentionsInvalid || mentionsExpired) {
        toast.error(tString("messages.invalidCode"));
        setCode("");
      } else {
        toast.error(message || tString("messages.unknownError"));
      }
    } finally {
      setCodeLoading(false);
    }
  };

  const handleMembershipSelect = async (businessId: number) => {
    try {
      setCodeLoading(true);
      const data = await StaffAPI.verifyLoginCode({
        selection_token: selectionToken,
        business_id: businessId,
      });
      if (StaffAPI.isMembershipSelectionResponse(data)) {
        throw new Error(tString("messages.unknownError"));
      }
      completeLogin(data);
    } catch (error) {
      console.error("Error selecting staff membership:", error);
      toast.error(localizeError(error) || tString("messages.unknownError"));
    } finally {
      setCodeLoading(false);
    }
  };

  const handleBackToEmail = () => {
    setStep("email");
    setCode("");
    setLinkToken("");
    onSignInLinkPendingChange?.(false);
    setSelectionToken("");
    setMemberships([]);
    setFieldErrors({});
  };

  const handleGoogleLogin = async () => {
    try {
      setGoogleLoading(true);
      if (typeof window !== "undefined") {
        // Persist the post-login destination across the Google OAuth round-trip.
        // Prefer the `redirect` query param set by proxy.ts/AuthGate; fall back
        // to the current pathname only when it's not the login page itself.
        const params = new URLSearchParams(window.location.search);
        const redirectParam = params.get("redirect") ?? "";
        const candidate = isSafeRedirectUrl(redirectParam)
          ? redirectParam
          : window.location.pathname.startsWith("/staff/login")
            ? ""
            : window.location.pathname;
        if (candidate) {
          localStorage.setItem("staff_auth_redirect_url", candidate);
        } else {
          localStorage.removeItem("staff_auth_redirect_url");
        }
      }
      const response = await StaffAPI.getStaffGoogleAuthURL(
        window.location.pathname,
      );
      if (response.url) {
        window.location.href = response.url;
      } else {
        toast.error(tString("messages.networkError"));
      }
    } catch (error) {
      console.error("Error initiating staff Google login:", error);
      toast.error(localizeError(error) || tString("messages.networkError"));
    } finally {
      setGoogleLoading(false);
    }
  };
  const content = (
    <>
      <div className="flex flex-col items-center text-center w-full mb-6">
        <div className="mb-4 p-3 bg-brand/10 rounded-full">
          <Users className="w-8 h-8 text-brand" />
        </div>
        {!isModal && (
          <>
            <h1 className="font-title text-4xl md:text-5xl text-ink-950 mb-2">
              {tString("title")}
            </h1>
            <p className="text-gray-600">{tString("subtitle")}</p>
          </>
        )}
      </div>

      {step === "link" ? (
        <div className="space-y-4">
          <div className="text-center space-y-2">
            <h2 className="font-title text-2xl text-ink-950">
              {tString("steps.link.title")}
            </h2>
            <p className="text-sm text-ink-600">
              {tString("steps.link.subtitle")}
            </p>
          </div>
          <Button
            color="primary"
            size="lg"
            className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
            onPress={handleRedeemLink}
            isLoading={codeLoading}
          >
            {tString("steps.link.button")}
          </Button>
          <Button
            variant="light"
            className="w-full"
            onPress={handleBackToEmail}
          >
            {tString("steps.link.otherWay")}
          </Button>
        </div>
      ) : step === "email" ? (
        <div className="space-y-6">
          {linkSpent ? (
            <p
              role="alert"
              className="rounded-2xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-900"
            >
              {tString("messages.linkInvalid")}
            </p>
          ) : null}
          {showGoogle && (
            <>
              <Button
                className="w-full bg-white border-2 border-gray-200 hover:border-gray-300 hover:bg-gray-50 text-gray-700 font-medium"
                size="lg"
                onPress={handleGoogleLogin}
                isLoading={googleLoading}
              >
                <GoogleG />
                {tString("steps.email.googleButton")}
              </Button>

              {emailOff ? null : <Divider className="my-2" />}
            </>
          )}

          {emailOff ? (
            <div
              role="note"
              className="space-y-3 rounded-2xl border border-warm-200 bg-warm-50 p-4 text-sm text-ink-700"
            >
              <p>{tString("steps.email.subtitleNoEmail")}</p>
              <ol className="list-decimal space-y-1.5 pl-5">
                {noEmailSteps.map((step) => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
            </div>
          ) : (
            <form
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                if (!loading) void handleRequestCode();
              }}
              className="space-y-6"
            >
              <AccessibleInput
                ref={emailRef}
                type="email"
                autoComplete="email"
                label={tString("steps.email.title")}
                placeholder={tString("steps.email.placeholder")}
                value={email}
                onValueChange={(v) => {
                  setEmail(v);
                  if (fieldErrors.email)
                    setFieldErrors((prev) => ({ ...prev, email: null }));
                }}
                isInvalid={!!fieldErrors.email}
                errorMessage={fieldErrors.email ?? undefined}
                startContent={<Mail className="w-4 h-4 text-gray-400" />}
                variant="bordered"
                size="lg"
                classNames={{
                  input: "text-base",
                  inputWrapper:
                    "border-gray-200 hover:border-gray-300 focus-within:border-brand",
                }}
              />

              <Button
                color="primary"
                size="lg"
                className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
                type="submit"
                isLoading={loading}
                endContent={!loading && <ArrowRight className="w-4 h-4" />}
              >
                {loading
                  ? tString("steps.email.sending")
                  : tString("steps.email.button")}
              </Button>

              <div className="text-center">
                <p className="text-sm text-gray-500">
                  {tString("steps.email.subtitle")}
                </p>
              </div>
            </form>
          )}
        </div>
      ) : step === "code" ? (
        <form
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            if (!codeLoading) void handleVerifyCode();
          }}
          className="space-y-6"
        >
          <div className="text-center">
            <div className="inline-flex items-center space-x-2 bg-brand/10 px-4 py-2 rounded-full">
              <Mail className="w-4 h-4 text-brand" />
              <span className="text-sm text-brand-dark font-medium">
                {email}
              </span>
            </div>
          </div>

          <AccessibleInput
            ref={codeRef}
            type="text"
            inputMode="numeric"
            autoComplete="one-time-code"
            label={tString("steps.code.title")}
            placeholder={tString("steps.code.placeholder")}
            value={code}
            onValueChange={(v) => {
              setCode(v.replace(/\D/g, "").slice(0, 6));
              if (fieldErrors.code)
                setFieldErrors((prev) => ({ ...prev, code: null }));
            }}
            isInvalid={!!fieldErrors.code}
            errorMessage={fieldErrors.code ?? undefined}
            startContent={<Key className="w-4 h-4 text-gray-400" />}
            variant="bordered"
            size="lg"
            classNames={{
              input: "text-base text-center tracking-widest font-mono",
              inputWrapper:
                "border-gray-200 hover:border-gray-300 focus-within:border-brand",
            }}
          />

          <div className="space-y-3">
            <Button
              color="primary"
              size="lg"
              className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
              type="submit"
              isLoading={codeLoading}
            >
              {codeLoading
                ? tString("steps.code.verifying")
                : tString("steps.code.button")}
            </Button>

            <div className="flex space-x-2">
              <Button
                variant="light"
                size="lg"
                className="flex-1"
                onPress={handleBackToEmail}
              >
                {tString("steps.code.backToEmail")}
              </Button>
              <Button
                variant="light"
                size="lg"
                className="flex-1"
                onPress={handleResendCode}
                isLoading={resendLoading}
                isDisabled={resendCooldown > 0 || resendLoading}
              >
                {resendCooldown > 0
                  ? tString("steps.code.resendIn").replace(
                      "{seconds}",
                      String(resendCooldown),
                    )
                  : tString("steps.code.resend")}
              </Button>
            </div>
          </div>

          <div className="text-center space-y-1">
            <p className="text-sm text-gray-500">
              {tString("steps.code.subtitle")}
            </p>
            <p className="text-xs text-gray-500">
              {tString("steps.code.notReceiving")}
            </p>
          </div>
        </form>
      ) : (
        <div className="space-y-4">
          <div className="text-center space-y-2">
            <h2 className="font-title text-2xl text-ink-950">
              {tString("steps.membership.title")}
            </h2>
            <p className="text-sm text-ink-600">
              {tString("steps.membership.subtitle")}
            </p>
          </div>
          <div className="space-y-3">
            {memberships.map((membership) => (
              <Button
                key={membership.business_id}
                variant="bordered"
                size="lg"
                className="w-full justify-between border-ink-200 text-ink-900"
                onPress={() => handleMembershipSelect(membership.business_id)}
                isLoading={codeLoading}
              >
                <span>
                  {membership.business_name ||
                    tString("steps.membership.unnamedBusiness")}
                </span>
                <span className="text-sm text-ink-500">{membership.role}</span>
              </Button>
            ))}
          </div>
          <Button
            variant="light"
            className="w-full"
            onPress={handleBackToEmail}
          >
            {tString("steps.membership.backToEmail")}
          </Button>
        </div>
      )}

      <Divider className="my-6" />

      <div className="text-center">
        <p className="text-xs text-gray-500">{tString("footer.poweredBy")}</p>
      </div>
    </>
  );

  if (isModal) {
    return <div className="w-full">{content}</div>;
  }

  return (
    <div className="min-h-screen bg-warm-50 flex items-center justify-center px-4 pb-4 pt-20">
      <div className="relative w-full max-w-md">
        <Card className="bg-white border border-ink-200 shadow-sm">
          <CardBody className="py-8 px-6">{content}</CardBody>
        </Card>
      </div>
    </div>
  );
}
