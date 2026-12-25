/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import StaffManagement from "./StaffManagement";
import * as StaffAPI from "../../api/staff";
import { positionsApi } from "@/api/positions";

let mockAuth: Record<string, unknown> = { isStaffUser: false };
let mockPermissions: string[] = [];

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("../../api/staff", () => ({
  getBusinessStaff: jest.fn(),
  inviteStaff: jest.fn(),
  removeStaff: jest.fn(),
  resendInvitation: jest.fn(),
  createStaffSignInLink: jest.fn(),
}));
jest.mock("@/api/positions", () => ({ positionsApi: { list: jest.fn() } }));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => mockAuth,
}));
// Heavy communication children have their own coverage — stub them out.
jest.mock("./chat/TeamChatPanel", () => ({
  __esModule: true,
  default: ({ canModerate }: { canModerate: boolean }) => (
    <div data-testid="team-chat" data-moderate={String(canModerate)} />
  ),
}));
jest.mock("./chat/AnnouncementComposer", () => ({ __esModule: true, default: () => null }));
jest.mock("./engagement/EngagementPanel", () => ({
  __esModule: true,
  default: ({ allowedTabs }: { allowedTabs: string[] }) => (
    <div data-testid="engagement">{allowedTabs.join(",")}</div>
  ),
}));
// Live floor (who's on tonight) self-fetches; stub to keep this suite focused.
jest.mock("./schedule/LiveFloorBoard", () => ({
  __esModule: true,
  default: () => <div data-testid="live-floor-board" />,
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    permissions: mockPermissions,
    rolePermissions: mockPermissions,
  }),
}));

const mockedStaff = StaffAPI as unknown as { getBusinessStaff: jest.Mock };
const mockedPositions = positionsApi as unknown as { list: jest.Mock };

function renderTeam(props: Partial<React.ComponentProps<typeof StaffManagement>> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <StaffManagement businessId="42" {...props} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  jest.clearAllMocks();
  mockAuth = { isStaffUser: false };
  mockPermissions = [];
  mockedPositions.list.mockResolvedValue([]);
});

describe("StaffManagement loading", () => {
  it("shows a structured skeleton (not dimmed content) while staff data loads", async () => {
    // Keep the fetch pending so we observe the loading branch.
    let resolveStaff: (v: unknown) => void = () => {};
    mockedStaff.getBusinessStaff.mockReturnValue(
      new Promise((res) => {
        resolveStaff = res;
      }),
    );
    renderTeam();
    // SkeletonList renders a polite live region labelled with the loading string.
    expect(await screen.findByRole("status")).toHaveAttribute(
      "aria-label",
      "common.loading",
    );
    // The loaded surfaces must NOT be present while loading (no faded/stale content).
    expect(screen.queryByText("dashboardSetup.title")).not.toBeInTheDocument();

    resolveStaff({ staff: [], pending_invitations: [] });
    await waitFor(() =>
      expect(screen.getByText("dashboardSetup.title")).toBeInTheDocument(),
    );
  });

  // L5-21: Comunicación must not blank behind TeamSkeleton while staffQuery loads.
  it("does not gate the communication sub-tab on staffQuery loading (L5-21)", async () => {
    mockedStaff.getBusinessStaff.mockReturnValue(new Promise(() => {}));
    renderTeam({ subTab: "communication" });
    // People-shaped skeleton must not replace chat while staff is still loading.
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    // Header stays mounted (shell S-9 + chat path). getTranslation stub echoes keys.
    expect(
      screen.getByRole("heading", {
        name: "businessDashboard.dashboard.staffManagement.title",
      }),
    ).toBeInTheDocument();
  });
});

describe("StaffManagement business timezone (R17)", () => {
  it("renders invitation dates in the business timezone, not the device/UTC clock", async () => {
    // expires_at is 2026-04-15T02:00:00Z. In Buenos Aires (UTC-3) that instant
    // is 2026-04-14 23:00 → calendar day Apr 14. The raw UTC/device day is
    // Apr 15. With businessTimezone set, the InvitationTable must show the
    // business-day (Apr 14) and never leak the UTC day (Apr 15).
    mockedStaff.getBusinessStaff.mockResolvedValue({
      staff: [],
      pending_invitations: [
        {
          id: 1,
          email: "cook@example.com",
          name: "Cook",
          role: "kitchen",
          business_id: 42,
          token: "tok",
          expires_at: "2026-04-15T02:00:00Z",
          created_at: "2026-04-10T00:00:00Z",
          status: "pending",
        },
      ],
    });
    renderTeam({ businessTimezone: "America/Argentina/Buenos_Aires" });

    const hasSubstring = (needle: string) => (content: string) =>
      content.includes(needle);
    // Business-day present…
    expect(
      await screen.findByText(hasSubstring("Apr 14")),
    ).toBeInTheDocument();
    // …and the UTC/device day absent.
    expect(screen.queryByText(hasSubstring("Apr 15"))).not.toBeInTheDocument();
  });
});

describe("StaffManagement L5-17 ConfirmationModal for resend/revoke", () => {
  it("opens ConfirmationModal for resend (not a bespoke Modal stack)", async () => {
    mockedStaff.getBusinessStaff.mockResolvedValue({
      staff: [],
      pending_invitations: [
        {
          id: 9,
          email: "new@example.com",
          name: "New Hire",
          role: "server",
          business_id: 42,
          token: "tok",
          expires_at: "2099-01-01T00:00:00Z",
          created_at: "2026-04-10T00:00:00Z",
          status: "pending",
        },
      ],
    });
    renderTeam();
    // Resend control on InvitationTable.
    const resend = await screen.findByRole("button", {
      name: "businessDashboard.dashboard.staffManagement.invitations.resendTooltip",
    });
    fireEvent.click(resend);
    // ConfirmationModal title (wired from resendModal.title).
    expect(
      await screen.findByText(
        "businessDashboard.dashboard.staffManagement.resendModal.title",
      ),
    ).toBeInTheDocument();
    // Description is a single body paragraph (ConfirmationModal), not the
    // old dual-header subtitle + branded callout stack.
    expect(
      screen.queryByText(
        "businessDashboard.dashboard.staffManagement.resendModal.subtitle",
      ),
    ).not.toBeInTheDocument();
  });
});

describe("StaffManagement cold start", () => {
  it("has one invite button with zero staff and invitations", async () => {
    mockedStaff.getBusinessStaff.mockResolvedValue({
      staff: [],
      pending_invitations: [],
    });
    renderTeam();
    // Cold start renders the guided setup checklist…
    await waitFor(() =>
      expect(
        screen.getByText("dashboardSetup.title"),
      ).toBeInTheDocument(),
    );
    // …and its step is the only invite button.
    expect(
      screen.getByRole("button", { name: "dashboardSetup.inviteAction" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", {
        name: /businessDashboard\.dashboard\.staffManagement\.buttons\.inviteStaff/,
      }),
    ).toBeNull();
  });
});

describe("StaffManagement before anyone has joined", () => {
  it("shows who was invited, not an empty staff table, and positions as the next step", async () => {
    mockedStaff.getBusinessStaff.mockResolvedValue({
      staff: [],
      pending_invitations: [
        {
          id: 9,
          email: "new@example.com",
          name: "New Hire",
          role: "server",
          business_id: 42,
          expires_at: "2099-01-01T00:00:00Z",
          created_at: "2026-04-10T00:00:00Z",
          status: "pending",
        },
      ],
    });
    renderTeam();
    expect(await screen.findByText("New Hire")).toBeInTheDocument();
    expect(screen.queryByText(/table\.noStaffYet/)).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "dashboardSetup.positionsAction" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "dashboardSetup.inviteAction" }),
    ).not.toBeInTheDocument();
    // With the setup step gone, the header has the invite button again.
    expect(
      screen.getByRole("button", { name: /buttons\.inviteStaff/ }),
    ).toBeInTheDocument();
  });
});

describe("StaffManagement sign-in link", () => {
  it("creates the link at once and shows it for sharing", async () => {
    mockedStaff.getBusinessStaff.mockResolvedValue({
      staff: [
        {
          id: 7,
          name: "Dana",
          email: "dana@x.com",
          role: "server",
          business_id: 42,
          is_active: true,
          created_at: "2026-07-01T00:00:00Z",
          updated_at: "",
        },
      ],
      pending_invitations: [],
    });
    const create = StaffAPI.createStaffSignInLink as jest.Mock;
    create.mockResolvedValue({
      staff_id: 7,
      sign_in_url: "https://pos.example/staff/login#staff_sign_in=1.t",
      expires_at: "2026-07-01T00:10:00Z",
      expires_in_minutes: 10,
    });
    renderTeam();

    fireEvent.click(await screen.findByRole("button", { name: /signInLinkNamed/ }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("42", 7));
    expect(create).toHaveBeenCalledTimes(1);
    expect(
      await screen.findByDisplayValue(
        "https://pos.example/staff/login#staff_sign_in=1.t",
      ),
    ).toBeInTheDocument();
  });
});

describe("StaffManagement controls follow the backend permission map", () => {
  const member = (id: number, name: string, role: string) => ({
    id,
    name,
    role,
    email: `${name}@x.com`,
    business_id: 42,
    is_active: true,
    created_at: "2026-07-01T00:00:00Z",
    updated_at: "",
  });
  const signInAs = (role: string, permissions: string[]) => {
    mockAuth = { isStaffUser: true, staffData: { id: 1, role } };
    mockPermissions = permissions;
  };

  beforeEach(() => {
    mockedStaff.getBusinessStaff.mockResolvedValue({
      staff: [member(7, "Dana", "server"), member(8, "Mara", "manager")],
      pending_invitations: [
        {
          id: 3,
          email: "cook@x.com",
          name: "Cook",
          role: "kitchen",
          business_id: 42,
          expires_at: "2126-04-15T02:00:00Z",
          created_at: "2026-04-10T00:00:00Z",
          status: "pending",
        },
      ],
    });
  });

  it("gives a server who may only read staff no actions", async () => {
    signInAs("server", ["staff:read"]);
    renderTeam();
    expect(await screen.findByText("Dana")).toBeInTheDocument();
    for (const name of [
      /inviteStaff/,
      /manageStaffNamed/,
      /removeStaffNamed/,
      /signInLinkNamed/,
      /setPinNamed/,
      /invitations\.(copyLink|resendTooltip|revokeTooltip)/,
    ]) {
      expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
    }
  });

  it("shows who is on the floor to whoever may manage the time clock", async () => {
    signInAs("server", ["staff:read"]);
    const { unmount } = renderTeam();
    await screen.findByText("Dana");
    expect(screen.queryByTestId("live-floor-board")).not.toBeInTheDocument();
    unmount();
    signInAs("manager", ["staff:read", "timeclock:manage"]);
    renderTeam();
    expect(await screen.findByTestId("live-floor-board")).toBeInTheDocument();
  });

  it("lets a manager act on lower roles but not on another manager", async () => {
    signInAs("manager", [
      "staff:read",
      "staff:invite",
      "staff:role",
      "staff:delete",
    ]);
    renderTeam();
    expect(await screen.findByText("Dana")).toBeInTheDocument();
    for (const name of [
      /manageStaffNamed/,
      /removeStaffNamed/,
      /signInLinkNamed/,
      /setPinNamed/,
    ]) {
      expect(screen.getAllByRole("button", { name })).toHaveLength(1);
    }
    expect(
      screen.getByRole("button", { name: /inviteStaff/ }),
    ).toBeInTheDocument();
  });

  it("opens the staff detail to whoever may assign positions", async () => {
    signInAs("manager", ["staff:read", "schedule:write"]);
    renderTeam();
    expect(await screen.findByText("Dana")).toBeInTheDocument();
    expect(
      screen.getAllByRole("button", { name: /manageStaffNamed/ }),
    ).toHaveLength(2);
  });

  it("keeps the owner's controls on everyone", async () => {
    renderTeam();
    expect(await screen.findByText("Dana")).toBeInTheDocument();
    for (const name of [/manageStaffNamed/, /removeStaffNamed/, /setPinNamed/]) {
      expect(screen.getAllByRole("button", { name })).toHaveLength(2);
    }
  });

  it("shows only messages to staff without communication permissions", async () => {
    signInAs("server", ["staff:read", "chat:read", "chat:send"]);
    renderTeam({ subTab: "communication" });
    expect(await screen.findByTestId("team-chat")).toHaveAttribute(
      "data-moderate",
      "false",
    );
    expect(screen.queryByText(/communication\.announcements/)).toBeNull();
    expect(screen.queryByText(/communication\.engagement/)).toBeNull();
  });

  it("opens only the engagement composers the viewer may use", async () => {
    signInAs("server", ["staff:read", "chat:moderate", "poll:manage"]);
    renderTeam({ subTab: "communication" });
    expect(await screen.findByTestId("team-chat")).toHaveAttribute(
      "data-moderate",
      "true",
    );
    fireEvent.click(screen.getByText(/communication\.engagement/));
    expect(await screen.findByTestId("engagement")).toHaveTextContent(/^polls$/);
  });
});
