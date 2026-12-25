"use client";

import React from "react";
import Link from "next/link";
import { Clock, LayoutGrid, LogOut, User } from "lucide-react";
import { useAuth } from "@/providers/HybridAuthProvider";
import { useLogout } from "@/hooks";
import { VENUES_OVERVIEW_PATH } from "@/utils/businessUrl";
import { staffHomeHref } from "@/app/(shop)/staff/login/staffHomeHref";
import { useStaffSignOut } from "@/hooks/useStaffSignOut";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";

const itemClass =
  "flex min-h-11 items-center gap-2 rounded-lg px-2.5 text-sm font-medium text-ink-700 transition-colors hover:bg-warm-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand";

/**
 * The way out of a venue, for the phone drawer: the owner's other restaurants
 * or the worker's own shift, account and log out. The site header that carries them on a desktop is not
 * shown on a phone's venue dashboard.
 */
export default function DrawerAccountLinks() {
  const { locale } = useSimpleLocale();
  const { isStaffUser } = useAuth();
  const { logout } = useLogout();
  const { signOut: signOutStaff, signOutDialog } = useStaffSignOut();
  const label = (key: string) =>
    String(getTranslation(`navigation.${key}`, locale));

  return (
    <div className="flex flex-wrap items-center gap-x-1 border-t border-warm-200/70 px-2 py-1 lg:hidden">
      {isStaffUser ? (
        <Link href={staffHomeHref(locale)} className={itemClass}>
          <Clock className="h-4 w-4" aria-hidden="true" />
          {label("myShift")}
        </Link>
      ) : (
        <Link href={VENUES_OVERVIEW_PATH} className={itemClass}>
          <LayoutGrid className="h-4 w-4" aria-hidden="true" />
          {label("venues")}
        </Link>
      )}
      <Link href="/account" className={itemClass}>
        <User className="h-4 w-4" aria-hidden="true" />
        {label("account")}
      </Link>
      <button
        type="button"
        onClick={() => void (isStaffUser ? signOutStaff() : logout())}
        className={itemClass}
      >
        <LogOut className="h-4 w-4" aria-hidden="true" />
        {label("logout")}
      </button>
      {signOutDialog}
    </div>
  );
}
