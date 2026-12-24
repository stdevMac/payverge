"use client";

import { useMemo } from "react";
import { useStaffPermissionsContext } from "@/contexts/StaffPermissionsContext";
import { getBillCapabilities, type BillCapabilities } from "@/utils/staffAuth";

/** What the signed-in operator may do on a bill. Owners may do everything. */
export function useBillCapabilities(): BillCapabilities {
  const { permissions, isStaff } = useStaffPermissionsContext();
  return useMemo(
    () => getBillCapabilities(permissions, !isStaff),
    [permissions, isStaff],
  );
}
