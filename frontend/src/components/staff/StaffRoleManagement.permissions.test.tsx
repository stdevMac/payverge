/** @jest-environment jsdom */
import React from "react";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import StaffRoleManagement from "./StaffRoleManagement";
import { toast } from "react-hot-toast";
import * as RBACAPI from "@/api/rbac";

jest.mock("@/api/rbac", () => ({
  getStaffPermissions: jest.fn(),
  grantCustomPermission: jest.fn(),
  revokeCustomPermission: jest.fn(),
  denyPermission: jest.fn(),
  removePermissionDeny: jest.fn(),
  getStaffAuditLog: jest.fn(),
  changeStaffRole: jest.fn(),
  deactivateStaff: jest.fn(),
  reactivateStaff: jest.fn(),
  SENSITIVE_PERMISSIONS: new Set([
    "bills:refund",
    "payroll:write",
    "fiscal:credit",
    "fiscal:credentials",
    "director:read",
    "director:write",
    "financial:withdraw",
    "financial:write",
    "staff:permissions",
    "staff:deactivate",
  ]),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => {
    const stripped =
      key.replace(
        /^businessDashboard\.dashboard\.staffManagement\.rbac\./,
        "",
      ) || key;
    const categoryMatch = stripped.match(/^rbacCategories\.(.+)$/);
    if (categoryMatch) {
      const category = categoryMatch[1];
      if (category === "crm") return "Crm";
      return category.charAt(0).toUpperCase() + category.slice(1);
    }
    return stripped;
  },
}));

jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("./StaffCompensationSection", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("./StaffPositionsSection", () => ({
  __esModule: true,
  default: ({ staffId, canSetRate }: { staffId: number; canSetRate: boolean }) => (
    <div>{`positions of ${staffId}, rate ${canSetRate}`}</div>
  ),
}));

const mockGetStaffPermissions = RBACAPI.getStaffPermissions as jest.Mock;
const mockGrant = RBACAPI.grantCustomPermission as jest.Mock;
const mockRevoke = RBACAPI.revokeCustomPermission as jest.Mock;
const mockDeny = RBACAPI.denyPermission as jest.Mock;
const mockRemoveDeny = RBACAPI.removePermissionDeny as jest.Mock;
const mockAudit = RBACAPI.getStaffAuditLog as jest.Mock;
const mockDeactivate = RBACAPI.deactivateStaff as jest.Mock;
const mockReactivate = RBACAPI.reactivateStaff as jest.Mock;

const staffMember = {
  id: 7,
  name: "Alex Server",
  email: "alex@example.com",
  role: "server" as const,
  is_active: true,
};

const permFixture: RBACAPI.StaffPermissions = {
  // Effective = role defaults + custom grant − denies
  permissions: ["bills:read", "analytics:sales"],
  role_permissions: ["bills:read", "menu:read"],
  custom_grants: ["analytics:sales"],
  custom_denies: ["menu:read"],
};

function renderModal(
  props: Partial<React.ComponentProps<typeof StaffRoleManagement>> = {},
  { openMore = true } = {},
) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={qc}>
      <StaffRoleManagement
        isOpen
        onClose={jest.fn()}
        staffMember={staffMember}
        businessId="42"
        onStaffUpdated={jest.fn()}
        isOwner={false}
        canEditPermissions
        {...props}
      />
    </QueryClientProvider>,
  );
  // Permissions, positions and pay wait behind "More options".
  const more = screen.queryByRole("button", { name: "moreOptions" });
  if (openMore && more) fireEvent.click(more);
  return view;
}

// The permissions request resolving and the modal committing the loaded
// grants are separate turns, so wait for fixture data (the custom grant), not
// just for the request to have been sent.
async function waitForPermissionsLoaded() {
  await waitFor(() => expect(mockGetStaffPermissions).toHaveBeenCalled());
  await screen.findByTestId("revoke-perm-analytics:sales");
}

describe("StaffRoleManagement custom permissions", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockGetStaffPermissions.mockResolvedValue(permFixture);
    mockAudit.mockResolvedValue({ audit_logs: [] });
    mockGrant.mockResolvedValue({ message: "ok" });
    mockRevoke.mockResolvedValue({ message: "ok" });
    mockDeny.mockResolvedValue({ message: "ok" });
    mockRemoveDeny.mockResolvedValue({ message: "ok" });
  });

  it("loads permissions when the modal is open and canEditPermissions is set", async () => {
    renderModal();
    await waitFor(() =>
      expect(mockGetStaffPermissions).toHaveBeenCalledWith("42", "7"),
    );
    expect(
      await screen.findByText("customPermissions.title"),
    ).toBeInTheDocument();
    expect(screen.getByText("analytics:sales")).toBeInTheDocument();
  });

  it("does not load or show custom permissions UI without canEditPermissions/isOwner", async () => {
    renderModal({ canEditPermissions: false, isOwner: false });
    await waitFor(() => expect(mockAudit).toHaveBeenCalled());
    expect(mockGetStaffPermissions).not.toHaveBeenCalled();
    expect(screen.queryByText("analytics:sales")).not.toBeInTheDocument();
  });

  it("shows only the sections the viewer may use", async () => {
    renderModal({
      canEditPermissions: false,
      canChangeRole: false,
      canDeactivate: false,
      canViewAudit: false,
    });
    expect(await screen.findByText("currentRoleHeader")).toBeInTheDocument();
    expect(screen.queryByText("changeRole.title")).not.toBeInTheDocument();
    expect(screen.queryByText("staffStatus.title")).not.toBeInTheDocument();
    expect(mockAudit).not.toHaveBeenCalled();
  });

  it("shows role and status first, and the rest on demand", async () => {
    renderModal({ canAssignPositions: true }, { openMore: false });
    expect(await screen.findByText("changeRole.title")).toBeInTheDocument();
    expect(screen.getByText("staffStatus.title")).toBeInTheDocument();
    expect(screen.queryByText("customPermissions.title")).toBeNull();
    expect(screen.queryByText(/positions of/)).toBeNull();

    const more = screen.getByRole("button", { name: "moreOptions" });
    expect(more).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(more);
    expect(await screen.findByText("customPermissions.title")).toBeInTheDocument();
    expect(screen.getByText(/positions of 7/)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "fewerOptions" }),
    ).toHaveAttribute("aria-expanded", "true");
  });

  it("needs no extra press when permissions are all the viewer may change", async () => {
    renderModal(
      { canChangeRole: false, canDeactivate: false },
      { openMore: false },
    );
    expect(await screen.findByText("customPermissions.title")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "moreOptions" })).toBeNull();
  });

  it("says that a new role signs the person out, and reports the change", async () => {
    (RBACAPI.changeStaffRole as jest.Mock).mockResolvedValue({ message: "ok" });
    const onRoleChanged = jest.fn();
    const { baseElement } = renderModal(
      { needsSignInLink: true, onRoleChanged },
      { openMore: false },
    );
    expect(screen.queryByText("changeRole.signOutNoteLink")).toBeNull();
    const nativeSelect = Array.from(baseElement.querySelectorAll("select")).find(
      (el) => el.querySelector('option[value="host"]'),
    ) as HTMLSelectElement;
    fireEvent.change(nativeSelect, { target: { value: "host" } });
    expect(
      await screen.findByText("changeRole.signOutNoteLink"),
    ).toBeInTheDocument();
    expect(onRoleChanged).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "changeRole.button" }));
    await waitFor(() => expect(onRoleChanged).toHaveBeenCalledTimes(1));
  });

  it("offers positions to whoever may assign them, and the rate to the owner", async () => {
    const { unmount } = renderModal({ canAssignPositions: true });
    expect(
      await screen.findByText("positions of 7, rate false"),
    ).toBeInTheDocument();
    unmount();
    renderModal({ isOwner: true, canAssignPositions: true });
    expect(
      await screen.findByText("positions of 7, rate true"),
    ).toBeInTheDocument();
  });

  it("hides positions from everyone else", async () => {
    renderModal();
    await waitForPermissionsLoaded();
    expect(screen.queryByText(/positions of/)).not.toBeInTheDocument();
  });

  it("says why a role with permissions the manager lacks is refused", async () => {
    (RBACAPI.changeStaffRole as jest.Mock).mockRejectedValue({
      isAxiosError: true,
      response: {
        status: 403,
        data: { code: "STAFF_ROLE_EXCEEDS_ACCESS", error: "raw" },
      },
    });
    const onRoleChanged = jest.fn();
    const { baseElement } = renderModal({ canChangeRole: true, onRoleChanged });
    await waitForPermissionsLoaded();
    const nativeSelect = Array.from(baseElement.querySelectorAll("select")).find(
      (el) => el.querySelector('option[value="host"]'),
    ) as HTMLSelectElement;
    fireEvent.change(nativeSelect, { target: { value: "host" } });
    fireEvent.click(
      await screen.findByRole("button", { name: "changeRole.button" }),
    );
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "This role includes permissions you do not have. Ask the owner to do this.",
      ),
    );
    expect(onRoleChanged).not.toHaveBeenCalled();
  });

  it("grants a permission not already in the effective set", async () => {
    renderModal();
    await waitFor(() =>
      expect(mockGetStaffPermissions).toHaveBeenCalledWith("42", "7"),
    );

    // Expand CRM category and grant crm:read (not held)
    fireEvent.click(await screen.findByText("Crm"));
    const grantBtn = await screen.findByTestId("grant-perm-crm:read");
    fireEvent.click(grantBtn);

    await waitFor(() =>
      expect(mockGrant).toHaveBeenCalledWith("42", "7", {
        permission: "crm:read",
        reason: undefined,
      }),
    );
  });

  it("sends optional reason when granting", async () => {
    renderModal();
    await waitForPermissionsLoaded();

    const reasonField = screen.getByPlaceholderText(
      "customPermissions.reasonPlaceholder",
    );
    fireEvent.change(reasonField, { target: { value: "needs CRM access" } });

    fireEvent.click(await screen.findByText("Crm"));
    fireEvent.click(await screen.findByTestId("grant-perm-crm:read"));

    await waitFor(() =>
      expect(mockGrant).toHaveBeenCalledWith("42", "7", {
        permission: "crm:read",
        reason: "needs CRM access",
      }),
    );
  });

  it("shows revoke only for custom grants; role defaults get deny not revoke", async () => {
    renderModal();
    await waitForPermissionsLoaded();

    // Custom grant appears in the grants list with a revoke control
    const grantsSection = screen
      .getByText("customPermissions.grantsTitle")
      .closest("div");
    expect(grantsSection).toBeTruthy();
    expect(
      within(grantsSection as HTMLElement).getByTestId(
        "revoke-perm-analytics:sales",
      ),
    ).toBeInTheDocument();

    // Expand bills category — bills:read is role-default + effective → Deny
    fireEvent.click(await screen.findByText("Bills"));
    expect(
      await screen.findByTestId("deny-perm-bills:read"),
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId("revoke-perm-bills:read"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("revoke-perm-cat-bills:read"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("grant-perm-bills:read"),
    ).not.toBeInTheDocument();
  });

  it("shows denied state and clears deny via API", async () => {
    renderModal();
    await waitForPermissionsLoaded();

    expect(
      await screen.findByText("customPermissions.deniesTitle"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("clear-deny-menu:read")).toBeInTheDocument();

    fireEvent.click(await screen.findByText("Menu"));
    expect(
      await screen.findByTestId("denied-chip-menu:read"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("clear-deny-cat-menu:read")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("clear-deny-menu:read"));
    await waitFor(() =>
      expect(mockRemoveDeny).toHaveBeenCalledWith("42", "7", {
        permission: "menu:read",
        reason: undefined,
      }),
    );
  });

  it("denies an effective role permission via API", async () => {
    renderModal();
    await waitForPermissionsLoaded();

    fireEvent.click(await screen.findByText("Bills"));
    fireEvent.click(await screen.findByTestId("deny-perm-bills:read"));

    await waitFor(() =>
      expect(mockDeny).toHaveBeenCalledWith("42", "7", {
        permission: "bills:read",
        reason: undefined,
      }),
    );
  });

  it("gates sensitive grant changes behind the confirmation modal and cancels safely", async () => {
    renderModal({ isOwner: true });
    await waitForPermissionsLoaded();

    fireEvent.click(await screen.findByText("Director"));
    fireEvent.click(await screen.findByTestId("grant-perm-director:read"));

    // A styled confirmation modal appears; the grant has not fired yet.
    const dialog = await screen.findByText(
      "customPermissions.sensitiveConfirmTitle",
    );
    expect(dialog).toBeInTheDocument();
    expect(mockGrant).not.toHaveBeenCalled();

    // Cancelling drops the pending action without calling the API.
    fireEvent.click(
      screen.getByText("customPermissions.sensitiveConfirmCancel"),
    );
    await waitFor(() =>
      expect(
        screen.queryByText("customPermissions.sensitiveConfirmTitle"),
      ).not.toBeInTheDocument(),
    );
    expect(mockGrant).not.toHaveBeenCalled();
  });

  it("performs the sensitive grant only after confirming in the modal", async () => {
    renderModal({ isOwner: true });
    await waitForPermissionsLoaded();

    fireEvent.click(await screen.findByText("Director"));
    fireEvent.click(await screen.findByTestId("grant-perm-director:read"));

    fireEvent.click(
      await screen.findByText("customPermissions.sensitiveConfirmButton"),
    );

    await waitFor(() =>
      expect(mockGrant).toHaveBeenCalledWith("42", "7", {
        permission: "director:read",
        reason: undefined,
      }),
    );
  });

  it("revokes a custom grant via the API", async () => {
    renderModal();
    await waitForPermissionsLoaded();

    fireEvent.click(screen.getByTestId("revoke-perm-analytics:sales"));

    await waitFor(() =>
      expect(mockRevoke).toHaveBeenCalledWith("42", "7", {
        permission: "analytics:sales",
        reason: undefined,
      }),
    );
  });

  it("shows custom permissions when isOwner even without canEditPermissions", async () => {
    renderModal({ isOwner: true, canEditPermissions: false });
    await waitFor(() =>
      expect(mockGetStaffPermissions).toHaveBeenCalledWith("42", "7"),
    );
    expect(screen.getByText("analytics:sales")).toBeInTheDocument();
  });

  // L5-24 Path B: deactivate must not fire until ConfirmationModal confirm.
  it("does not call deactivateStaff until the confirm modal is confirmed", async () => {
    mockDeactivate.mockResolvedValue({ message: "ok" });
    renderModal();
    await waitFor(() => expect(mockAudit).toHaveBeenCalled());

    const reasonField = screen.getByPlaceholderText(
      "staffStatus.deactivate.reasonPlaceholder",
    );
    fireEvent.change(reasonField, { target: { value: "left the team" } });

    fireEvent.click(screen.getByText("staffStatus.deactivate.button"));

    // Confirm modal with soft/reversible copy appears; API not yet called.
    expect(
      await screen.findByText("staffStatus.deactivate.confirmTitle"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("staffStatus.deactivate.confirmDescription"),
    ).toBeInTheDocument();
    expect(mockDeactivate).not.toHaveBeenCalled();

    fireEvent.click(
      screen.getByText("staffStatus.deactivate.confirmAction"),
    );
    await waitFor(() =>
      expect(mockDeactivate).toHaveBeenCalledWith("42", "7", {
        reason: "left the team",
      }),
    );
  });

  it("filters grant catalog to actor grantable permissions", async () => {
    renderModal({
      grantablePermissions: ["crm:read", "bills:read", "menu:read"],
    });
    await waitForPermissionsLoaded();

    // CRM is grantable
    fireEvent.click(await screen.findByText("Crm"));
    expect(
      await screen.findByTestId("grant-perm-crm:read"),
    ).toBeInTheDocument();

    // Director is outside actor role set — category omitted
    expect(screen.queryByText("Director")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("grant-perm-director:read"),
    ).not.toBeInTheDocument();
  });

  it("shows full catalog for owners even without grantablePermissions", async () => {
    renderModal({ isOwner: true, grantablePermissions: null });
    await waitForPermissionsLoaded();
    fireEvent.click(await screen.findByText("Director"));
    expect(
      await screen.findByTestId("grant-perm-director:read"),
    ).toBeInTheDocument();
  });

  it("reactivates an inactive staff membership and refreshes the staff list", async () => {
    mockReactivate.mockResolvedValue({ message: "ok" });
    const onStaffUpdated = jest.fn();
    const onClose = jest.fn();
    renderModal({
      staffMember: { ...staffMember, is_active: false },
      onStaffUpdated,
      onClose,
    });

    fireEvent.click(
      await screen.findByRole("button", {
        name: "staffStatus.reactivate.button",
      }),
    );

    await waitFor(() =>
      expect(mockReactivate).toHaveBeenCalledWith("42", "7", { reason: "" }),
    );
    expect(onStaffUpdated).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
