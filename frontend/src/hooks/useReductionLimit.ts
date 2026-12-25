"use client";

import { useStaffPermissionsContext } from "@/contexts/StaffPermissionsContext";
import { hasPerm } from "@/constants/permissions";

/**
 * What this person may take off a bill, by removing a dish or by cancelling an
 * order or a delivery. Mirrors BillReductionLimitFor in the backend, which has
 * the last word:
 *  - "none": no limit
 *  - "kitchen": a cook may also refuse accepted orders while nothing is paid
 *  - "waiting": only what still waits for approval
 */
export type ReductionLimit = "none" | "kitchen" | "waiting";

export function useReductionLimit(): ReductionLimit {
  const { isStaff, isManager, permissions } = useStaffPermissionsContext();
  if (!isStaff || isManager || hasPerm(permissions, "bills:refund")) {
    return "none";
  }
  return hasPerm(permissions, "orders:kitchen") &&
    !["bills:payment", "bills:items", "bills:write"].some((p) =>
      hasPerm(permissions, p),
    )
    ? "kitchen"
    : "waiting";
}
