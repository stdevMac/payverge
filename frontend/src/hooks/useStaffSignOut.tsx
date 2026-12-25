"use client";

import React, { useCallback, useState } from "react";
import ConfirmationModal from "@/components/business/modals/ConfirmationModal";
import { useInstance } from "@/hooks/useInstance";
import { isPublicDemo } from "@/lib/instance/instanceInfo";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { clearStaffSession, redirectToStaffLogin } from "@/utils/staffAuth";

/**
 * True when staff cannot sign in by themselves: no email code and no Google,
 * only a link from the owner or a manager.
 */
export function useStaffNeedsSignInLink(): boolean {
  const { isOff, instance } = useInstance();
  return isOff("email") && isOff("google_oauth") && !isPublicDemo(instance);
}

/**
 * Signs a staff member out. Where only a manager can let them back in, it asks
 * first: render `signOutDialog` next to the button that calls `signOut`.
 */
export function useStaffSignOut(beforeSignOut?: () => Promise<unknown>) {
  const { locale } = useSimpleLocale();
  const needsLink = useStaffNeedsSignInLink();
  const [asking, setAsking] = useState(false);
  const [signingOut, setSigningOut] = useState(false);
  const t = (key: string) =>
    String(getTranslation(`navigation.staffLogout.${key}`, locale));

  const leave = useCallback(async () => {
    setSigningOut(true);
    try {
      await beforeSignOut?.();
      // Owns the single POST /staff/logout; a second one would always 401.
      await clearStaffSession();
    } finally {
      redirectToStaffLogin();
    }
  }, [beforeSignOut]);

  const signOut = useCallback(async () => {
    if (needsLink) setAsking(true);
    else await leave();
  }, [needsLink, leave]);

  const signOutDialog = needsLink ? (
    <ConfirmationModal
      isOpen={asking}
      onOpenChange={() => setAsking(false)}
      title={t("title")}
      description={t("description")}
      confirmLabel={t("confirm")}
      onConfirm={leave}
      // Above the phone drawers it is opened from.
      zIndexClass="z-[210]"
    />
  ) : null;

  return { signOut, signingOut, signOutDialog };
}
