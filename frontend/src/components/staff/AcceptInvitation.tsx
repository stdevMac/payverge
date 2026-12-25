"use client";

import React, { useState, useEffect, useCallback, useRef } from "react";
import {
  Card,
  CardBody,
  CardHeader,
  Button,
  Input,
  Chip,
  Divider,
} from "@nextui-org/react";
import { UserPlus, Building, User } from "lucide-react";
import { toast } from "react-hot-toast";
import { useRouter, useSearchParams } from "next/navigation";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { useAuth } from "@/providers/HybridAuthProvider";
import {
  clearStaffSession,
  openAsNewSession,
  setStaffData,
} from "@/utils/staffAuth";
import { logout as logoutCurrentSession } from "@/api/auth";
import * as StaffAPI from "../../api/staff";
import type { StaffInvitationPreviewResponse } from "../../api/staff";
import { getSearchParam } from "@/utils/nextRouteParams";
import { classifyInvitationError, type InvitationErrorKind } from "./invitationError";
import { useInstance } from "@/hooks/useInstance";
import { useApiErrorMessage } from "@/i18n/useApiErrorMessage";
import { getApiErrorCode } from "@/utils/apiError";
import { SESSION_HINT_KEY } from "@/utils/refreshAuth";
import { staffHomeHref } from "@/app/(shop)/staff/login/staffHomeHref";

interface AcceptInvitationProps {
  token?: string;
}

const roleColors = {
  manager: "primary",
  server: "success",
  host: "warning",
  kitchen: "secondary",
} as const;

export default function AcceptInvitation({
  token: propToken,
}: AcceptInvitationProps) {
  const { locale } = useSimpleLocale();
  const localizeError = useApiErrorMessage();
  const {
    refreshStaffData,
    isInitialized,
    isStaffUser,
    isOAuthUser,
    isWeb3User,
    oauthData,
    staffData,
    walletAddress,
  } = useAuth();
  const router = useRouter();
  const searchParams = useSearchParams();
  const token = (propToken || getSearchParam(searchParams, "token") || "").trim();

  const emailOff = useInstance().isOff("email");

  const [name, setName] = useState("");
  const [nameError, setNameError] = useState(false);
  const nameRef = useRef<HTMLInputElement>(null);
  const [loading, setLoading] = useState(false);
  const [invitationData, setInvitationData] =
    useState<StaffInvitationPreviewResponse | null>(null);
  const [step, setStep] = useState<"loading" | "form" | "error">(
    token ? "loading" : "error",
  );
  const [errorMessage, setErrorMessage] = useState("");
  const [errorKind, setErrorKind] = useState<InvitationErrorKind>(
    token ? "transient" : "permanent",
  );

  // P2-22: the accept POST overwrites the shared refresh_token cookie. If this
  // browser already holds a session (owner on the front-desk computer, another
  // staff member), require an explicit sign-out before accepting so we never
  // silently clobber someone else's session.
  const [sessionAcknowledged, setSessionAcknowledged] = useState(false);
  const [signingOut, setSigningOut] = useState(false);

  const activeSessionLabel =
    oauthData?.email || staffData?.email || walletAddress || "";
  const hasForeignSession =
    isInitialized &&
    !sessionAcknowledged &&
    (isOAuthUser || isWeb3User || isStaffUser);

  const handleSignOutAndContinue = async () => {
    try {
      setSigningOut(true);
      if (isStaffUser) {
        await clearStaffSession();
      } else {
        await logoutCurrentSession();
      }
      setSessionAcknowledged(true);
    } catch (error) {
      console.error("Error signing out before invitation accept:", error);
      toast.error(tString("existingSession.signOutFailed"));
    } finally {
      setSigningOut(false);
    }
  };

  // Translation helper
  const tString = useCallback(
    (key: string): string => {
      const fullKey = `staffInvitation.${key}`;
      const result = getTranslation(fullKey, locale);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  // Get role label with translation
  const getRoleLabel = useCallback(
    (role: string): string => {
      return tString(`roles.${role}`) || role;
    },
    [tString],
  );

  // Get translated list items
  const getWhatHappensNextItems = useCallback((): string[] => {
    const items = getTranslation(
      emailOff
        ? "staffInvitation.form.whatHappensNext.itemsNoEmail"
        : "staffInvitation.form.whatHappensNext.items",
      locale,
    );
    return Array.isArray(items) ? items : [];
  }, [emailOff, locale]);

  useEffect(() => {
    if (!token) {
      setErrorMessage(tString("messages.invalidLink"));
      setErrorKind("permanent");
      setStep("error");
      return;
    }

    let isMounted = true;

    const loadInvitation = async () => {
      try {
        const preview = await StaffAPI.getInvitationPreview(token);
        if (!isMounted) {
          return;
        }
        setInvitationData(preview);
        setName(preview.name || "");
        setErrorMessage("");
        setStep("form");
      } catch (error) {
        if (!isMounted) {
          return;
        }
        const message =
          localizeError(error) || tString("messages.acceptFailed");
        setInvitationData(null);
        setErrorMessage(message);
        setErrorKind(classifyInvitationError(message, getApiErrorCode(error)));
        setStep("error");
        toast.error(message);
      }
    };

    setStep("loading");
    void loadInvitation();

    return () => {
      isMounted = false;
    };
  }, [token, tString, localizeError]);

  // The invitation signs the person in, so the next thing they see is the
  // screen they work on, the same one that every later sign-in opens.
  const openWorkScreen = async (businessName?: string) => {
    const home = staffHomeHref(locale);
    if (sessionAcknowledged || !isInitialized) {
      // The page still holds, or is still loading, whoever was signed in before.
      try {
        localStorage.setItem(SESSION_HINT_KEY, "1");
      } catch {
        // Storage unavailable: the new page asks the server anyway.
      }
      openAsNewSession(home);
      return;
    }
    toast.success(
      businessName
        ? tString("messages.welcome").replace("{business}", businessName)
        : tString("messages.accountCreated"),
    );
    try {
      await refreshStaffData();
    } catch (error) {
      console.error("Error refreshing staff data after joining:", error);
    }
    router.push(home);
  };

  const handleAcceptInvitation = async (event: React.FormEvent) => {
    event.preventDefault();
    if (loading) return;
    if (!name.trim()) {
      setNameError(true);
      nameRef.current?.focus();
      return;
    }

    if (!token) {
      toast.error(tString("messages.invalidToken"));
      return;
    }

    try {
      setLoading(true);
      const data = await StaffAPI.acceptInvitation({
        token,
        name: name.trim(),
      });

      setStaffData({
        ...data.staff,
        is_active: true,
      });
      await openWorkScreen(data.business_name || invitationData?.business_name);
    } catch (error) {
      console.error("Error accepting invitation:", error);
      toast.error(localizeError(error) || tString("messages.acceptFailed"));
      setLoading(false);
    }
  };

  if (step === "loading") {
    return (
      <div className="min-h-screen bg-warm-50 flex items-center justify-center px-4 pb-4 pt-20">
        <Card className="bg-white border border-ink-200 shadow-sm">
          <CardBody className="p-8 text-center">
            <div className="animate-spin w-8 h-8 border-2 border-brand border-t-transparent rounded-full mx-auto mb-4"></div>
            <p className="text-gray-600">{tString("loading.validating")}</p>
          </CardBody>
        </Card>
      </div>
    );
  }

  if (step === "error") {
    const isPermanent = errorKind === "permanent";
    return (
      <div className="min-h-screen bg-warm-50 flex items-center justify-center px-4 pb-4 pt-20">
        <div className="relative w-full max-w-md">
          <Card className="bg-white border border-ink-200 shadow-sm">
            <CardBody className="p-8 text-center space-y-6">
              <div className="flex justify-center">
                <div className="p-4 bg-red-50 border border-red-200 rounded-2xl">
                  <UserPlus className="w-10 h-10 text-red-700" />
                </div>
              </div>
              <div>
                <h1 className="text-2xl font-light tracking-wide text-gray-900 mb-2">
                  {isPermanent
                    ? tString("messages.expiredTitle")
                    : tString("messages.transientTitle")}
                </h1>
                <p className="text-gray-600">
                  {isPermanent
                    ? tString("messages.expiredHelp")
                    : tString("messages.transientHelp")}
                </p>
              </div>
              {isPermanent ? (
                <Button
                  color="primary"
                  size="lg"
                  className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
                  onPress={() => router.push("/staff/login")}
                >
                  {tString("actions.backToLogin")}
                </Button>
              ) : (
                <Button
                  color="primary"
                  size="lg"
                  className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
                  onPress={() => window.location.reload()}
                >
                  {tString("actions.tryAgain")}
                </Button>
              )}
            </CardBody>
          </Card>
        </div>
      </div>
    );
  }

  if (hasForeignSession) {
    return (
      <div className="min-h-screen bg-warm-50 flex items-center justify-center px-4 pb-4 pt-20">
        <div className="relative w-full max-w-md">
          <Card className="bg-white border border-ink-200 shadow-sm">
            <CardBody className="p-8 text-center space-y-6">
              <div className="flex justify-center">
                <div className="p-4 bg-amber-50 border border-amber-200 rounded-2xl">
                  <UserPlus className="w-10 h-10 text-amber-700" />
                </div>
              </div>
              <div>
                <h1 className="text-2xl font-light tracking-wide text-gray-900 mb-2">
                  {tString("existingSession.title")}
                </h1>
                <p className="text-gray-600">
                  {tString("existingSession.description")}
                </p>
                {activeSessionLabel ? (
                  <p className="mt-2 text-sm font-medium text-gray-900">
                    {activeSessionLabel}
                  </p>
                ) : null}
              </div>
              <div className="space-y-3">
                <Button
                  color="primary"
                  size="lg"
                  className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
                  onPress={handleSignOutAndContinue}
                  isLoading={signingOut}
                >
                  {tString("existingSession.signOutCta")}
                </Button>
                <Button
                  variant="bordered"
                  size="lg"
                  className="w-full"
                  onPress={() => router.push("/")}
                >
                  {tString("existingSession.cancelCta")}
                </Button>
              </div>
            </CardBody>
          </Card>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-warm-50 flex items-center justify-center px-4 pb-4 pt-20">
      <div className="relative w-full max-w-md">
        <Card className="bg-white border border-ink-200 shadow-sm">
          <CardHeader className="text-center pb-2">
            <div className="w-full">
              <div className="flex justify-center mb-4">
                <div className="p-3 bg-brand/10 rounded-2xl">
                  <UserPlus className="w-8 h-8 text-brand" />
                </div>
              </div>
              <h1 className="text-2xl font-light tracking-wide text-gray-900">
                {tString("title")}
              </h1>
              <p className="text-gray-600 mt-2">{tString("subtitle")}</p>
            </div>
          </CardHeader>

          <CardBody className="pt-2">
            <form
              noValidate
              onSubmit={(event) => void handleAcceptInvitation(event)}
              className="space-y-6"
            >
              {/* Invitation Info */}
              <div className="bg-brand/10 p-4 rounded-xl space-y-3">
                <div className="flex items-center space-x-2">
                  <Building className="w-4 h-4 text-brand" />
                  <span className="text-sm font-medium text-brand-dark">
                    {invitationData?.business_name || tString("form.invitationInfo.title")}
                  </span>
                </div>
                {invitationData ? (
                  <div className="space-y-2 rounded-xl bg-white border border-ink-200 p-3 text-sm text-gray-700">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-gray-500">
                        {tString("form.invitationInfo.emailLabel")}
                      </span>
                      <span className="font-medium text-gray-900">{invitationData.email}</span>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-gray-500">{tString("form.invitationInfo.roleLabel")}</span>
                      <Chip
                        color={roleColors[invitationData.role as keyof typeof roleColors] || "default"}
                        variant="flat"
                        size="sm"
                      >
                        {getRoleLabel(invitationData.role)}
                      </Chip>
                    </div>
                  </div>
                ) : null}
              </div>

              {/* Name Input */}
              <Input
                ref={nameRef}
                type="text"
                isInvalid={nameError}
                errorMessage={tString("messages.nameRequired")}
                label={tString("form.nameField.label")}
                placeholder={tString("form.nameField.placeholder")}
                value={name}
                onValueChange={(value) => {
                  setName(value);
                  setNameError(false);
                }}
                autoComplete="name"
                startContent={<User className="w-4 h-4 text-gray-400" />}
                variant="bordered"
                size="lg"
                classNames={{
                  input: "text-base",
                  inputWrapper:
                    "border-gray-200 hover:border-gray-300 focus-within:border-brand",
                }}
              />

              {/* Accept Button */}
              <Button
                color="primary"
                size="lg"
                className="w-full bg-brand hover:bg-brand-dark text-white font-medium"
                type="submit"
                isLoading={loading}
              >
                {loading
                  ? tString("form.buttons.accepting")
                  : tString("form.buttons.accept")}
              </Button>

              {/* Info */}
              <div className="bg-gray-50 p-4 rounded-xl">
                <h2 className="font-medium text-gray-900 mb-2">
                  {tString("form.whatHappensNext.title")}
                </h2>
                <ul className="text-sm text-gray-600 space-y-1">
                  {getWhatHappensNextItems().map((item, index) => (
                    <li key={index}>• {item}</li>
                  ))}
                </ul>
              </div>
            </form>

            <Divider className="my-6" />

            <div className="text-center">
              <p className="text-xs text-gray-500">
                {tString("footer.poweredBy")}
              </p>
            </div>
          </CardBody>
        </Card>
      </div>
    </div>
  );
}
