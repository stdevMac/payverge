"use client";

import React, { Suspense, useCallback, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import StaffLogin, {
  readSignInLinkToken,
} from "../../../../components/staff/StaffLogin";
import { useAuth } from "@/providers/HybridAuthProvider";
import toast from "react-hot-toast";
import { getSearchParam } from "@/utils/nextRouteParams";
import { isSafeRedirectUrl } from "@/utils/safeRedirect";
import { clearAssistantSessions } from "@/utils/assistantSession";
import { releasePushSubscription } from "@/utils/releasePushSubscription";
import { openAsNewSession } from "@/utils/staffAuth";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { RouteLoadingFallback } from "@/components/ui/AsyncState";
import { staffHomeHref } from "./staffHomeHref";

const STAFF_ERROR_KEYS: Record<string, string> = {
  not_found: "notFound",
  inactive: "inactive",
  cancelled: "cancelled",
  state_expired: "stateExpired",
  unverified_email: "unverifiedEmail",
  membership_selection_required: "membershipSelection",
};

function StaffLoginPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { locale } = useSimpleLocale();
  const tString = useCallback(
    (key: string): string => {
      const result = getTranslation(`staffLogin.errors.${key}`, locale);
      return typeof result === "string" && result.length > 0 ? result : key;
    },
    [locale],
  );
  const {
    refreshStaffData,
    isInitialized,
    isLoading,
    isStaffUser,
    isOAuthUser,
    isWeb3User,
  } = useAuth();
  const alreadyAuthed = isStaffUser || isOAuthUser || isWeb3User;
  // Read before StaffLogin removes the token from the address bar.
  const [linkPending, setLinkPending] = useState(
    () => readSignInLinkToken() !== null,
  );

  useEffect(() => {
    const error = getSearchParam(searchParams, "staff_error");
    if (!error) return;

    toast.error(tString(STAFF_ERROR_KEYS[error] ?? "generic"));

    router.replace("/staff/login");
  }, [searchParams, router, tString]);

  // Authenticated users that land back on /staff/login (browser back
  // button, bookmark, stale email link) should bounce to their dashboard
  // instead of being asked to log in again. Wait for HybridAuthProvider
  // to finish initialising so we don't redirect during the first paint.
  // A sign-in link is the exception: on a shared device it replaces the
  // session that is already there, so keep its screen until it is used or left.
  useEffect(() => {
    if (!isInitialized || isLoading || linkPending) return;
    if (!alreadyAuthed) return;
    const redirectParam = getSearchParam(searchParams, "redirect");
    const safeRedirect =
      redirectParam &&
      isSafeRedirectUrl(redirectParam) &&
      !redirectParam.startsWith("/staff/login")
        ? redirectParam
        : null;
    // Authenticated staff bounce to their own mobile-first dashboard (Slice 1);
    // an explicit ?redirect= still wins. Non-staff operators keep /dashboard.
    const fallback = isStaffUser ? staffHomeHref(locale) : "/dashboard";
    router.replace(safeRedirect ?? fallback);
  }, [
    isInitialized,
    isLoading,
    linkPending,
    alreadyAuthed,
    isStaffUser,
    searchParams,
    router,
    locale,
  ]);

  const handleLoginSuccess = async () => {
    const redirectParam = getSearchParam(searchParams, "redirect");
    const safeRedirect =
      redirectParam &&
      isSafeRedirectUrl(redirectParam) &&
      !redirectParam.startsWith("/staff/login")
        ? redirectParam
        : null;
    // Staff land on their own mobile-first dashboard (Slice 1). An explicit
    // ?redirect= still wins (deep-links into operator service tools, etc.).
    const destination = safeRedirect ?? staffHomeHref(locale);

    // An unfinished bootstrap may still be loading the previous session.
    if (linkPending && (alreadyAuthed || !isInitialized || isLoading)) {
      // This device belongs to somebody else now: no more notices for the
      // previous person, and none of their assistant conversations.
      await releasePushSubscription();
      clearAssistantSessions();
      openAsNewSession(destination);
      return;
    }

    try {
      await refreshStaffData();
      await new Promise((resolve) => setTimeout(resolve, 100));
    } catch (error) {
      console.error("[StaffLoginPage] Failed to refresh auth data:", error);
    } finally {
      router.push(destination);
    }
  };

  return (
    <StaffLogin
      onLoginSuccess={handleLoginSuccess}
      onSignInLinkPendingChange={setLinkPending}
    />
  );
}

export default function StaffLoginClient() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <StaffLoginPageInner />
    </Suspense>
  );
}
