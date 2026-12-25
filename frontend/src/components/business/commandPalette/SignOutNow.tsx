"use client";

import React, { useEffect, useRef } from "react";
import { useLogout } from "@/hooks";
import { useStaffSignOut } from "@/hooks/useStaffSignOut";

/** Signs the person out as soon as it is shown, with the same question as the menu. */
export default function SignOutNow({ isStaffUser }: { isStaffUser: boolean }) {
  const { logout } = useLogout();
  const { signOut, signOutDialog } = useStaffSignOut();
  const started = useRef(false);
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void (isStaffUser ? signOut() : logout());
  });
  return <>{signOutDialog}</>;
}
