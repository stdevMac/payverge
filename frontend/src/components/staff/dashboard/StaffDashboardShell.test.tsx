/** @jest-environment jsdom */

import React from "react";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

let mockSearchParams: URLSearchParams | null = null;
const mockShowError = jest.fn();
const mockReplace = jest.fn();
let mockPush = {
  isSupported: false,
  isSubscribed: false,
  subscribe: jest.fn(),
};

jest.mock("next/navigation", () => ({
  useRouter: () => ({ replace: mockReplace }),
  useSearchParams: () => mockSearchParams,
  usePathname: () => "/staff/home",
}));

const resolvedStaffAuth = {
  isInitialized: true,
  isLoading: false,
  isStaffUser: true,
  sessionInfoError: false,
  staffData: {
    id: 7,
    name: "Test Staff",
    email: "staff@test.com",
    role: "server" as const,
    business_id: 1,
    business_name: "Test Biz",
  },
};
let mockStaffAuth = { ...resolvedStaffAuth };
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => mockStaffAuth,
}));

const mockRequestInstall = jest.fn<Promise<void>, []>();
const mockRecordDashboardVisit = jest.fn();
let mockInstallState = "unavailable";
const mockClearStaffSession = jest.fn<Promise<void>, []>();
const mockRedirectToStaffLogin = jest.fn();
jest.mock("@/utils/staffAuth", () => ({
  ...jest.requireActual("@/utils/staffAuth"),
  clearStaffSession: () => mockClearStaffSession(),
  redirectToStaffLogin: () => mockRedirectToStaffLogin(),
}));

jest.mock("@/providers/PwaInstallProvider", () => ({
  usePwaInstall: () => ({
    state: mockInstallState,
    requestInstall: mockRequestInstall,
    recordDashboardVisit: mockRecordDashboardVisit,
  }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: jest.fn((key: string) => key),
}));

jest.mock("@/hooks/useStaffRealtime", () => ({
  useStaffRealtime: () => {},
}));

jest.mock("@/hooks/useSSEEvents", () => ({
  useSSEEvents: () => {},
}));

jest.mock("@/hooks/usePushSubscription", () => ({
  usePushSubscription: () => mockPush,
}));

jest.mock("@/utils/intlLocale", () => ({
  intlLocaleFor: (l: string) => l,
}));

jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: mockShowError }),
}));

jest.mock("@/api/coverage", () => ({
  coverageApi: {
    listOpen: jest.fn().mockResolvedValue([]),
    listMine: jest.fn().mockResolvedValue([]),
    claim: jest.fn(),
    acceptSwap: jest.fn(),
  },
}));

jest.mock("@/api/positions", () => ({
  positionsApi: { list: jest.fn().mockResolvedValue([]) },
}));

jest.mock("@/api/queryKeys", () => ({
  queryKeys: {
    coverage: {
      open: () => ["coverage", "open"],
      mine: () => ["coverage", "mine"],
    },
    engagement: {
      badges: (businessId: string) => ["engagement", businessId, "badges"],
    },
  },
}));

jest.mock("@/api/engagementBadges", () => ({
  engagementBadgesApi: {
    get: jest
      .fn()
      .mockResolvedValue({ unacked_announcements: 0, pending_checklists: 0 }),
  },
}));

jest.mock("@/api/notifications", () => ({
  notificationsApi: {
    unreadCount: jest.fn().mockResolvedValue(0),
    list: jest.fn().mockResolvedValue([]),
    markRead: jest.fn(),
  },
}));

// Stub child components so only the shell's routing logic is tested.
// Each stub renders a predictable data-testid so we know the right
// branch activated.
jest.mock("./MyScheduleView", () => ({
  __esModule: true,
  default: () => <div data-testid="schedule-view">Schedule</div>,
}));

jest.mock("./CoverageBoard", () => ({
  __esModule: true,
  default: ({ error, onRetry }: { error: boolean; onRetry: () => void }) => (
    <div data-testid="coverage-view" data-error={String(error)}>
      Coverage
      <button onClick={onRetry}>retry coverage</button>
    </div>
  ),
}));

// The Today tab renders StaffTodayHome (which composes TodayCard); stub it so
// this routing test doesn't need every home data source wired up.
jest.mock("./StaffTodayHome", () => ({
  __esModule: true,
  default: () => <div data-testid="today-view">Today</div>,
}));

jest.mock("./ChatList", () => ({
  __esModule: true,
  default: () => <div data-testid="chat-view">Chat</div>,
}));
jest.mock("./AnnouncementsFeed", () => ({
  __esModule: true,
  default: () => <div data-testid="announcements-view">Announcements</div>,
}));

jest.mock("./StaffMore", () => {
  const actual = jest.requireActual("./StaffMore");
  return actual; // use real StaffMore so deep-link section routing works
});

import StaffDashboardShell from "./StaffDashboardShell";

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

describe("StaffDashboardShell deep-link resolution", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockSearchParams = null;
    mockInstallState = "unavailable";
    mockStaffAuth = { ...resolvedStaffAuth };
    mockRequestInstall.mockReset();
    mockRequestInstall.mockResolvedValue(undefined);
    mockRecordDashboardVisit.mockReset();
  });

  it("renders the today tab by default when no tab param is present", () => {
    wrap(<StaffDashboardShell />);
    expect(screen.getByTestId("today-view")).toBeInTheDocument();
  });

  it("waits here while an unclear session check is retried", () => {
    const signedOut = {
      ...resolvedStaffAuth,
      isStaffUser: false,
      staffData: null as unknown as typeof resolvedStaffAuth.staffData,
    };
    mockReplace.mockClear();
    localStorage.setItem("payverge_had_session", "1");
    mockStaffAuth = { ...signedOut, sessionInfoError: true };
    const view = wrap(<StaffDashboardShell />);
    expect(mockReplace).not.toHaveBeenCalled();
    view.unmount();

    mockStaffAuth = signedOut;
    wrap(<StaffDashboardShell />);
    expect(mockReplace).toHaveBeenCalledWith("/staff/login");
    localStorage.removeItem("payverge_had_session");
  });

  it("records resolved staff home once across ordinary rerenders", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const view = render(
      <QueryClientProvider client={client}>
        <StaffDashboardShell />
      </QueryClientProvider>,
    );
    expect(mockRecordDashboardVisit).toHaveBeenCalledTimes(1);
    expect(mockRecordDashboardVisit).toHaveBeenCalledWith("/staff/home");

    view.rerender(
      <QueryClientProvider client={client}>
        <StaffDashboardShell />
      </QueryClientProvider>,
    );
    expect(mockRecordDashboardVisit).toHaveBeenCalledTimes(1);
  });

  it("leaves room for the fixed site header and starts every tab at its top", async () => {
    const scrollTo = jest.spyOn(window, "scrollTo").mockImplementation(() => {});
    const { container } = wrap(<StaffDashboardShell />);
    // The header is 56px high, 64px from md on.
    expect(container.firstElementChild).toHaveClass("pt-20");
    scrollTo.mockClear();
    fireEvent.click(screen.getAllByRole("button", { name: /chat/i })[0]);
    expect(await screen.findByTestId("chat-view")).toBeInTheDocument();
    expect(scrollTo).toHaveBeenCalledWith(0, 0);
    scrollTo.mockRestore();
  });

  it("renders the schedule tab when ?tab=schedule", () => {
    mockSearchParams = new URLSearchParams({ tab: "schedule" });
    wrap(<StaffDashboardShell />);
    expect(screen.getByTestId("schedule-view")).toBeInTheDocument();
  });

  it("renders the More tab with coverage sub-surface when ?tab=coverage", () => {
    mockSearchParams = new URLSearchParams({ tab: "coverage" });
    wrap(<StaffDashboardShell />);
    // The shell routes coverage into the More tab with initialSection="coverage".
    // StaffMore renders the coverage render-prop (which renders CoverageBoard).
    expect(screen.getByTestId("coverage-view")).toBeInTheDocument();
  });

  it("renders the today tab when ?tab is an invalid/unknown value", () => {
    mockSearchParams = new URLSearchParams({ tab: "garbage" });
    wrap(<StaffDashboardShell />);
    expect(screen.getByTestId("today-view")).toBeInTheDocument();
  });

  it("renders the chat tab when ?tab=chat", () => {
    mockSearchParams = new URLSearchParams({ tab: "chat" });
    wrap(<StaffDashboardShell />);
    expect(screen.getByTestId("chat-view")).toBeInTheDocument();
  });

  it("opens the announcements a notification links to when ?tab=announcements", () => {
    mockSearchParams = new URLSearchParams({ tab: "announcements" });
    wrap(<StaffDashboardShell />);
    expect(screen.getByTestId("announcements-view")).toBeInTheDocument();
  });

  it("renders the More tab with menu when ?tab=more", () => {
    mockSearchParams = new URLSearchParams({ tab: "more" });
    wrap(<StaffDashboardShell />);
    // "more" with no section → menu. StaffMore shows the menu title.
    expect(
      screen.getByText("staffAvailability.menu.title"),
    ).toBeInTheDocument();
  });

  it("is money-free in all rendered tabs", () => {
    mockSearchParams = new URLSearchParams({ tab: "schedule" });
    const { container } = wrap(<StaffDashboardShell />);
    expect(container.textContent || "").not.toMatch(/\$/);
  });

  it("guards rapid staff install activation and recovers after rejection", async () => {
    mockSearchParams = new URLSearchParams({ tab: "more" });
    let rejectInstall!: (reason?: unknown) => void;
    mockRequestInstall.mockImplementation(
      () =>
        new Promise<void>((_resolve, reject) => {
          rejectInstall = reject;
        }),
    );
    wrap(
      <React.StrictMode>
        <StaffDashboardShell />
      </React.StrictMode>,
    );

    const action = screen.getByRole("button", { name: /pwa\.account\.label/i });
    act(() => {
      fireEvent.click(action);
      fireEvent.click(action);
    });
    expect(mockRequestInstall).toHaveBeenCalledTimes(1);
    expect(action).toBeDisabled();
    expect(action).toHaveAttribute("aria-busy", "true");

    rejectInstall(new Error("prompt failed"));
    await waitFor(() => {
      expect(action).not.toBeDisabled();
      expect(action).toHaveAttribute("aria-busy", "false");
    });
  });

  it("hides the staff install action only when installed", () => {
    mockSearchParams = new URLSearchParams({ tab: "more" });
    mockInstallState = "installed";
    wrap(<StaffDashboardShell />);
    expect(
      screen.queryByRole("button", { name: /pwa\.account\.label/i }),
    ).toBeNull();
  });

  it("signs out with one logout call after cancelling queries, then reloads to login", async () => {
    mockSearchParams = new URLSearchParams({ tab: "profile" });
    mockClearStaffSession.mockResolvedValue(undefined);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const cancel = jest.spyOn(qc, "cancelQueries");
    render(
      <QueryClientProvider client={qc}>
        <StaffDashboardShell />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: /profile\.signOut/ }));

    await waitFor(() =>
      expect(mockRedirectToStaffLogin).toHaveBeenCalledTimes(1),
    );
    expect(mockClearStaffSession).toHaveBeenCalledTimes(1);
    expect(cancel).toHaveBeenCalled();
    expect(cancel.mock.invocationCallOrder[0]).toBeLessThan(
      mockClearStaffSession.mock.invocationCallOrder[0],
    );
  });
});

describe("StaffDashboardShell failures", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockSearchParams = null;
    localStorage.clear();
  });
  afterEach(() => {
    mockPush = { isSupported: false, isSubscribed: false, subscribe: jest.fn() };
    Reflect.deleteProperty(window, "Notification");
  });

  it.each([
    ["default", "staffNotifications.push.error"],
    ["denied", "staffNotifications.push.denied"],
  ])(
    "explains a failed alerts opt-in (permission %s)",
    async (permission, message) => {
      Object.defineProperty(window, "Notification", {
        configurable: true,
        value: { permission },
      });
      mockPush = {
        isSupported: true,
        isSubscribed: false,
        subscribe: jest.fn().mockRejectedValue(new Error("no")),
      };
      wrap(<StaffDashboardShell />);
      fireEvent.click(
        screen.getByRole("button", { name: "staffNotifications.push.enable" }),
      );
      await waitFor(() => expect(mockShowError).toHaveBeenCalledWith(message));
    },
  );

  it("offers alerts to the next person after someone turned them down", () => {
    mockPush = { isSupported: true, isSubscribed: false, subscribe: jest.fn() };
    const enable = { name: "staffNotifications.push.enable" };
    const cat = wrap(<StaffDashboardShell />);
    fireEvent.click(
      screen.getByRole("button", { name: "staffNotifications.push.dismiss" }),
    );
    expect(screen.queryByRole("button", enable)).toBeNull();
    cat.unmount();

    const again = wrap(<StaffDashboardShell />);
    expect(screen.queryByRole("button", enable)).toBeNull();
    again.unmount();

    mockStaffAuth = {
      ...resolvedStaffAuth,
      staffData: { ...resolvedStaffAuth.staffData, id: 8 },
    };
    wrap(<StaffDashboardShell />);
    expect(screen.getByRole("button", enable)).toBeInTheDocument();
    mockStaffAuth = { ...resolvedStaffAuth };
  });

  it("tells the coverage board a list failed and refetches only that one", async () => {
    const { coverageApi } = jest.requireMock("@/api/coverage");
    coverageApi.listOpen.mockRejectedValueOnce(new Error("offline"));
    mockSearchParams = new URLSearchParams({ tab: "coverage" });
    wrap(<StaffDashboardShell />);
    await waitFor(() =>
      expect(screen.getByTestId("coverage-view")).toHaveAttribute(
        "data-error",
        "true",
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "retry coverage" }));
    await waitFor(() =>
      expect(screen.getByTestId("coverage-view")).toHaveAttribute(
        "data-error",
        "false",
      ),
    );
    expect(coverageApi.listOpen).toHaveBeenCalledTimes(2);
    expect(coverageApi.listMine).toHaveBeenCalledTimes(1);
  });
});
