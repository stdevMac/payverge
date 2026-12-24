import { axiosInstance } from "@/api/tools/instance";
import { hasAllPerms, hasPerm } from "@/constants/permissions";
import {
  resolveStaffTabs,
  type StaffTabResolveOpts,
} from "@/constants/staffTabAccess";
import { clearAssistantSessions } from "@/utils/assistantSession";
import { apiCache } from "@/utils/cache";
import { releasePushSubscription } from "@/utils/releasePushSubscription";

export interface StaffData {
  id: number;
  name: string;
  email: string;
  role: "manager" | "server" | "host" | "kitchen";
  business_id: number;
  business_name?: string;
  business_slug?: string;
  is_active: boolean;
  last_login_at?: string;
}

export interface StaffSession {
  staff: StaffData;
  business: {
    id: number;
    name: string;
    business_id?: string;
  };
}

// Staff session data lives in HybridAuthProvider (hydrated from the
// /auth/session-info httpOnly-cookie endpoint). setStaffData is retained
// only for the post-login flow in StaffLogin/AcceptInvitation which hand
// data off to the provider via its own context. There is no getter here;
// components must read from useAuth().staffData instead.
let _staffData: StaffData | null = null;

export const setStaffData = (staffData: StaffData): void => {
  _staffData = staffData;
};

const clearStaffData = (): void => {
  _staffData = null;
};

// Clear all staff session data (backend clears httpOnly cookie)
export const clearStaffSession = async (): Promise<void> => {
  const released = releasePushSubscription();
  try {
    await axiosInstance.post("/staff/logout");
  } catch (error) {
    console.error("Error calling staff logout:", error);
  }
  await released;
  clearStaffData();
  apiCache.endSession();
  clearAssistantSessions();
};

/**
 * Leave a signed-out staff session with a full page load. A client-side
 * router navigation keeps the auth provider's refresh timer, cached queries
 * and dashboard polling alive for a moment, and they fire 401s against the
 * cleared cookie. `replace` keeps the signed-in page out of history.
 * `returnTo` brings the staff member back to that path after signing in.
 */
export const redirectToStaffLogin = (returnTo?: string): void => {
  window.location.replace(
    returnTo
      ? `/staff/login?redirect=${encodeURIComponent(returnTo)}`
      : "/staff/login",
  );
};

/**
 * Continue after a sign-in that replaced another person's session. The full
 * page load drops everything the auth provider and caches hold about them.
 */
export const openAsNewSession = (path: string): void => {
  window.location.replace(path);
};

/**
 * Domain-level staff permission check against effective permission keys.
 * True if the principal has `{domain}:read` or any `{domain}:*` key.
 */
export function hasStaffPermission(
  permissions: string[] | null | undefined,
  domain:
    | "menu"
    | "tables"
    | "bills"
    | "financial"
    | "staff"
    | "analytics"
    | "settings"
    | "plugins"
    | "counter"
    | "inventory",
): boolean {
  const p = permissions ?? [];
  return p.some((x) => x === `${domain}:read` || x.startsWith(`${domain}:`));
}

/** @deprecated Prefer resolveStaffTabs(permissions). Temporary shim for non-dashboard call sites. */
export function getAllowedStaffTabs(
  role: string,
  ctx?: StaffTabResolveOpts & { permissions?: string[] },
): string[] {
  void role;
  if (ctx?.permissions) {
    return resolveStaffTabs(ctx.permissions, ctx);
  }
  // Fail closed — do not invent fat role maps
  return ["overview"];
}

interface PermissionCheckedActiveTabParams {
  activeTab: string;
  allowedTabs: string[];
  authResolved: boolean;
  fallbackTab?: string;
}

export const getPermissionCheckedActiveTab = ({
  activeTab,
  allowedTabs,
  authResolved,
  fallbackTab = "overview",
}: PermissionCheckedActiveTabParams): string => {
  if (authResolved && !allowedTabs.includes(activeTab)) {
    return fallbackTab;
  }
  return activeTab;
};

interface DashboardPrincipalResolutionParams {
  isStaffUser: boolean;
  hasStaffData: boolean;
  staffPermissionsLoading: boolean;
  isWeb3User: boolean;
  isOAuthUser: boolean;
}

/**
 * A staff principal is not permission-resolved until both its session profile
 * and effective permissions have hydrated. Treating the cookie alone as a
 * resolved principal can reject a valid cold dashboard deep link against the
 * temporary overview-only allowlist and permanently rewrite its URL.
 */
export const isDashboardPrincipalResolved = ({
  isStaffUser,
  hasStaffData,
  staffPermissionsLoading,
  isWeb3User,
  isOAuthUser,
}: DashboardPrincipalResolutionParams): boolean => {
  if (isStaffUser) {
    return hasStaffData && !staffPermissionsLoading;
  }
  return isWeb3User || isOAuthUser;
};

export const getRoleColor = (role: string): string => {
  const roleColors = {
    manager: "primary",
    server: "success",
    host: "warning",
    kitchen: "secondary",
  };

  return roleColors[role as keyof typeof roleColors] || "default";
};

export interface ReservationCapabilities {
  canRead: boolean;
  canCreate: boolean;
  canEdit: boolean; // backend: reservations:write
  canDelete: boolean; // backend: reservations:delete
  canManageSettings: boolean; // backend: reservations:settings
}

/** Capability flags from effective permissions (reservations:*). */
export function getReservationCapabilities(
  permissions: string[] | null | undefined,
): ReservationCapabilities {
  const p = permissions ?? [];
  return {
    canRead: hasPerm(p, "reservations:read"),
    canCreate: hasPerm(p, "reservations:create"),
    canEdit: hasPerm(p, "reservations:write"),
    canDelete: hasPerm(p, "reservations:delete"),
    canManageSettings: hasPerm(p, "reservations:settings"),
  };
}

export interface TableCapabilities {
  /** Create tables and spaces, and duplicate spaces. */
  canCreate: boolean; // backend: tables:create
  /** Delete tables and spaces. */
  canDelete: boolean; // backend: tables:delete
}

/** Capability flags from effective permissions (tables:*). */
export function getTableCapabilities(
  permissions: string[] | null | undefined,
): TableCapabilities {
  const p = permissions ?? [];
  return {
    canCreate: hasPerm(p, "tables:create"),
    canDelete: hasPerm(p, "tables:delete"),
  };
}

export interface DeliveryCapabilities {
  canReadSettings: boolean; // backend: delivery:settings:read
  canEditSettings: boolean; // backend: delivery:settings:write
  canReadDispatch: boolean; // backend: delivery:dispatch:read
  canEditDispatch: boolean; // backend: delivery:dispatch:write
  canReadDrivers: boolean; // backend: delivery:drivers:read
  canEditDrivers: boolean; // backend: delivery:drivers:write
}

/** Capability flags from effective permissions (delivery:*). */
export function getDeliveryCapabilities(
  permissions: string[] | null | undefined,
): DeliveryCapabilities {
  const p = permissions ?? [];
  return {
    canReadSettings: hasPerm(p, "delivery:settings:read"),
    canEditSettings: hasPerm(p, "delivery:settings:write"),
    canReadDispatch: hasPerm(p, "delivery:dispatch:read"),
    canEditDispatch: hasPerm(p, "delivery:dispatch:write"),
    canReadDrivers: hasPerm(p, "delivery:drivers:read"),
    canEditDrivers: hasPerm(p, "delivery:drivers:write"),
  };
}

export interface KitchenCapabilities {
  /** Can the user activate kitchen/orders when feature is off? settings:write. */
  canActivate: boolean;
  /** Can the user move orders through kitchen status states? orders:status. */
  canUpdateOrderStatus: boolean;
}

/** Bill actions and the permissions the backend asks for on each. */
const BILL_CAPABILITY_PERMISSIONS = {
  /** Read payment breakdown, ledger, and pending guest requests. */
  canViewPayments: ["bills:read"],
  /** Record, confirm or reject an in-person tender. */
  canRecordPayment: ["bills:payment"],
  /** The dialog also quotes and sends the kitchen order. */
  canCreateBill: ["bills:create", "orders:create"],
  canEditItems: ["bills:items"],
  /** Bill details such as the fiscal customer. */
  canEditBill: ["bills:write"],
  canCloseBill: ["bills:close"],
  /** Void a bill or refund a payment. Owner-only unless delegated. */
  canVoidOrRefund: ["bills:refund"],
  /** MercadoPago Point and counter QR: terminals, charge, status, cancel. */
  canChargeMercadoPago: ["plugins:payments"],
  /** List and request noncustodial crypto refunds. */
  canRequestCryptoRefund: ["refunds:crypto:request"],
  /** Approve, reject or submit them. */
  canApproveCryptoRefund: ["refunds:crypto:approve"],
  canUpdateOrders: ["orders:status"],
} as const;

export type BillCapabilities = Record<
  keyof typeof BILL_CAPABILITY_PERMISSIONS,
  boolean
>;

/** Bill capabilities. Owners are special-cased full access. */
export function getBillCapabilities(
  permissions: string[] | null | undefined,
  isOwner: boolean,
): BillCapabilities {
  const p = permissions ?? [];
  return Object.fromEntries(
    Object.entries(BILL_CAPABILITY_PERMISSIONS).map(([key, required]) => [
      key,
      isOwner || hasAllPerms(p, required),
    ]),
  ) as BillCapabilities;
}

/** Kitchen capabilities from effective permissions. */
export function getKitchenCapabilities(
  permissions: string[] | null | undefined,
): KitchenCapabilities {
  const p = permissions ?? [];
  return {
    canActivate: hasPerm(p, "settings:write"),
    canUpdateOrderStatus: hasPerm(p, "orders:status"),
  };
}

export interface AiWaiterCapabilities {
  canViewConfig: boolean; // owner only
  canViewConversations: boolean;
  canViewInsights: boolean;
  canReply: boolean;
  canClose: boolean;
  canForceRelease: boolean;
}

/**
 * AI Waiter capabilities from effective permissions.
 * Owners (OAuth/Web3 principal, no staff role) get full access including config.
 */
export function getAiWaiterCapabilities(
  permissions: string[] | null | undefined,
  isOwner: boolean,
): AiWaiterCapabilities {
  if (isOwner) {
    return {
      canViewConfig: true,
      canViewConversations: true,
      canViewInsights: true,
      canReply: true,
      canClose: true,
      canForceRelease: true,
    };
  }
  const p = permissions ?? [];
  return {
    canViewConfig: false,
    canViewConversations: hasPerm(p, "ai_waiter:read"),
    canViewInsights: hasPerm(p, "ai_waiter:insights"),
    canReply: hasPerm(p, "ai_waiter:reply"),
    canClose: hasPerm(p, "ai_waiter:write"),
    canForceRelease: hasPerm(p, "ai_waiter:write"),
  };
}
