/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import DashboardLayout from "../DashboardLayout";
import { useBusinessAccess } from "@/hooks/useBusinessAccess";

// DashboardLayout calls useBusinessAccess (React Query) directly, so the shell
// must render inside a QueryClientProvider. Disable retries so the stubbed
// access fetch never schedules background work during the smoke render.
function renderShell(ui: React.ReactElement) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>{ui}</QueryClientProvider>,
  );
}

jest.mock("../DashboardSidebar", () => ({
  __esModule: true,
  // Like the real footer, the Help menu is not rendered while the tour runs.
  default: ({
    onStartTutorial,
    tutorialOpen,
  }: {
    onStartTutorial?: () => void;
    tutorialOpen?: boolean;
  }) => (
    <aside data-testid="sidebar">
      {tutorialOpen ? null : (
        <>
          <button type="button" data-testid="sidebar-help-menu">
            help
          </button>
          <button type="button" onClick={onStartTutorial}>
            start tour
          </button>
        </>
      )}
    </aside>
  ),
}));

jest.mock("../sidebar/DrawerAccountLinks", () => ({
  __esModule: true,
  default: () => null,
}));

let mockAiOff = false;
jest.mock("@/hooks/useInstance", () => ({
  useInstance: () => ({
    instance: null,
    isOff: (feature: string) => feature === "ai" && mockAiOff,
  }),
}));

// The ⌘K provider calls useBusinessAccess (React Query); this shell smoke test
// doesn't stand up a QueryClient. Stub it to a passthrough — the palette has
// its own dedicated test suite. The trigger pill still resolves its (no-op)
// context via the stubbed useCommandPalette export.
jest.mock("../commandPalette/CommandPaletteProvider", () => ({
  CommandPaletteProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useCommandPalette: () => ({
    open: false,
    openPalette: () => {},
    closePalette: () => {},
    toggle: () => {},
    ready: false,
  }),
}));

// The M4 MobileTodayBar derives rail badges via useRailBadges → these two
// hooks. The chat one opens an SSE EventSource that jsdom lacks — stub both
// (same pattern as the DashboardSidebar suites).
jest.mock("@/hooks/useFailedInvoiceCount", () => ({
  useFailedInvoiceCount: jest.fn(() => 0),
}));
jest.mock("@/hooks/useChatUnreadCount", () => ({
  useChatUnreadCount: jest.fn(() => 0),
}));

// DashboardLayout calls useBusinessAccess, whose queryFn would otherwise fire a
// real fetch (and log an error) under jsdom. Stub it to a settled active business so
// the shell renders deterministically without leaking a background request.
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: jest.fn(() => ({
    access: null,
    loading: false,
    error: null,
    hasAccess: true,
    isSuspended: false,
    lockState: "active",
    aiConfigured: true,
    refetch: async () => {},
  })),
}));

jest.mock("@/components/auth/AuthModal", () => ({
  AuthModal: () => null,
  __esModule: true,
  default: () => null,
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: () => {} }),
  getTranslation: (_key: string, _locale: string) => _key,
}));

// LegacyOfflineQueueNotice reads useToast. Provide a stub so the shell renders
// without a ToastProvider wrapper.
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({
    showSuccess: jest.fn(),
    showError: jest.fn(),
    showInfo: jest.fn(),
    showWarning: jest.fn(),
  }),
}));

jest.mock("@/components/ui/OfflineBanner", () => ({
  OfflineBanner: () => <div data-testid="offline-banner" />,
}));

describe("DashboardLayout", () => {
  const mockUseBusinessAccess = useBusinessAccess as jest.Mock;
  const business = {
    id: 1,
    name: "Test",
    custom_url: "test",
  } as any;

  beforeEach(() => {
    mockUseBusinessAccess.mockClear();
  });

  it("shows the offline banner below the room for the fixed top menu", () => {
    const { container, getByTestId } = renderShell(
      <DashboardLayout
        business={business}
        loading={false}
        authLoading={false}
        error={null}
        isConnected
        activeTab="overview"
        setActiveTab={() => {}}
        sidebarOpen={false}
        setSidebarOpen={() => {}}
      >
        <div />
      </DashboardLayout>,
    );
    const spacer = container.querySelector(".hidden.h-16.lg\\:block");
    expect(spacer).not.toBeNull();
    expect(
      spacer!.compareDocumentPosition(getByTestId("offline-banner")) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("renders children and shell when business is present", () => {
    const { container, getByTestId, getByText } = renderShell(
      <DashboardLayout
        business={business}
        loading={false}
        authLoading={false}
        error={null}
        activeTab="overview"
        setActiveTab={() => {}}
        sidebarOpen={false}
        setSidebarOpen={() => {}}
        isConnected
      >
        <div>tab content</div>
      </DashboardLayout>,
    );
    expect(getByTestId("sidebar")).toBeTruthy();
    expect(getByText("tab content")).toBeTruthy();
    expect(getByTestId("dashboard-shell")).toBeTruthy();
    // The (shop) layout owns the page's one <main id="main-content">; the
    // shell must not nest a second landmark or duplicate the id.
    expect(container.querySelector("main")).toBeNull();
    expect(container.querySelector("#main-content")).toBeNull();
    const content = container.querySelector("[data-dashboard-scroller]");
    expect(content).toHaveAttribute("tabindex", "0");
    expect(content?.className).toMatch(/min-w-0/);
    expect(mockUseBusinessAccess).toHaveBeenCalledWith(1);
    expect(screen.queryByTestId("ops-assistant-fab")).not.toBeInTheDocument();
  });

  // Cross-lane note from the #657 strip: the shell root is
  // `h-[100dvh] overflow-hidden` and the content <div> is the real scroller, so
  // `window.scrollY` is pinned at 0 and `document.scrollHeight` is ~viewport on
  // EVERY operator tab. A QA harness measuring the window will report "page
  // cannot scroll" for every tab forever — an artifact of the fixed-sidebar
  // shell, not a per-tab defect. `#main-content` is not a usable hook either:
  // it is the (shop) layout's outer, non-scrolling <main> landmark.
  // `[data-dashboard-scroller]` is the unambiguous handle; it is a data
  // attribute, so it changes no layout.
  it("exposes the real scroll container behind a stable hook", () => {
    const { container, getByTestId } = renderShell(
      <DashboardLayout
        business={business}
        loading={false}
        authLoading={false}
        error={null}
        activeTab="overview"
        setActiveTab={() => {}}
        sidebarOpen={false}
        setSidebarOpen={() => {}}
        isConnected
      >
        <div>tab content</div>
      </DashboardLayout>,
    );

    const scrollers = container.querySelectorAll("[data-dashboard-scroller]");
    expect(scrollers).toHaveLength(1);

    const scroller = scrollers[0];
    expect(scroller.tagName).toBe("DIV");
    expect(scroller.className).toMatch(/overflow-auto/);
    expect(scroller.className).toMatch(/min-h-0/);

    // The window-pinning half of the artifact, asserted as intended shell
    // behavior so nobody "fixes" it to satisfy a probe.
    const shell = getByTestId("dashboard-shell");
    expect(shell.className).toMatch(/overflow-hidden/);
    expect(shell.className).toMatch(/h-\[100dvh\]/);
    expect(shell.contains(scroller)).toBe(true);
  });

  it("keeps the last-good shell when a business refetch flakes (#773)", () => {
    const { getByTestId, getByText, queryByText } = renderShell(
      <DashboardLayout
        business={business}
        loading={false}
        authLoading={false}
        error="business:generic"
        activeTab="tables"
        setActiveTab={() => {}}
        sidebarOpen={false}
        setSidebarOpen={() => {}}
        isConnected
      >
        <div>tables content</div>
      </DashboardLayout>,
    );

    expect(getByTestId("dashboard-shell")).toBeTruthy();
    expect(getByText("tables content")).toBeTruthy();
    expect(queryByText("businessDashboard.error.title")).toBeNull();
    expect(queryByText("businessDashboard.error.loadFailed")).toBeNull();
  });

  it("renders without crashing when business=null and loading=true", () => {
    const { container } = renderShell(
      <DashboardLayout
        business={null}
        loading
        authLoading={false}
        error={null}
        activeTab="overview"
        setActiveTab={() => {}}
        sidebarOpen={false}
        setSidebarOpen={() => {}}
        isConnected={false}
      >
        <div />
      </DashboardLayout>,
    );
    expect(container).toBeTruthy();
    expect(mockUseBusinessAccess).toHaveBeenCalledWith(undefined);
  });

  it("on phones, opens the full navigation from the bottom bar", () => {
    const setSidebarOpen = jest.fn();
    sessionStorage.clear();
    const bar = (onboarding_completed_at: string | null) => {
      const view = renderShell(
        <DashboardLayout
          business={{ ...business, onboarding_completed_at }}
          loading={false}
          authLoading={false}
          error={null}
          activeTab="overview"
          setActiveTab={() => {}}
          sidebarOpen={false}
          setSidebarOpen={setSidebarOpen}
          isConnected
        >
          <div />
        </DashboardLayout>,
      );
      const labels = within(
        screen.getByRole("navigation", { name: /mobileNav\.label/ }),
      )
        .getAllByRole("button")
        .map((button) => button.textContent!.replace("businessDashboard.", ""));
      return { ...view, labels };
    };

    const service = bar("2026-01-01T00:00:00Z");
    expect(service.labels).toEqual([
      "tabs.overview",
      "tabs.kitchen",
      "tabs.reservations",
      "mobileNav.more",
    ]);
    service.unmount();

    const setup = bar(null);
    expect(setup.labels).toEqual([
      "tabs.overview",
      "tabs.menu",
      "tabs.tables",
      "mobileNav.more",
    ]);
    fireEvent.click(screen.getByRole("button", { name: /mobileNav\.more/ }));
    expect(setSidebarOpen).toHaveBeenCalledWith(true);
  });

  describe("guided tour", () => {
    let rects: jest.SpyInstance;
    beforeEach(() => {
      mockAiOff = false;
      // jsdom has no layout; the focus trap skips elements without a box.
      rects = jest
        .spyOn(HTMLElement.prototype, "getClientRects")
        .mockReturnValue([{}] as unknown as DOMRectList);
    });
    afterEach(() => rects.mockRestore());

    const startTour = () => {
      renderShell(
        <DashboardLayout
          business={business}
          loading={false}
          authLoading={false}
          error={null}
          activeTab="overview"
          setActiveTab={() => {}}
          sidebarOpen
          setSidebarOpen={() => {}}
          isConnected
        >
          <button type="button">page action</button>
        </DashboardLayout>,
      );
      const trigger = screen.getByRole("button", { name: "start tour" });
      trigger.focus();
      fireEvent.click(trigger);
    };

    it("is a named modal dialog that holds focus, and Escape sends it to Help", () => {
      startTour();
      const dialog = screen.getByRole("dialog");
      expect(dialog).toHaveAttribute("aria-modal", "true");
      expect(dialog).toHaveAccessibleName();
      expect(dialog).toContainElement(document.activeElement as HTMLElement);
      expect(
        screen.queryByRole("button", { name: "page action" }),
      ).not.toBeInTheDocument();

      fireEvent.keyDown(document.activeElement!, { key: "Escape" });
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "page action" }),
      ).toBeInTheDocument();
      expect(screen.getByTestId("sidebar-help-menu")).toHaveFocus();
    });

    it("walks from the menu to payments in that order, without pictures", () => {
      startTour();
      const dialog = screen.getByRole("dialog");
      const seen: string[] = [];
      while (!screen.queryByText(/tutorial\.supportTitle$/) && seen.length < 9) {
        const step = within(dialog).getByText(/tutorial\.steps\./);
        seen.push(step.textContent!.replace(/.*tutorial\.steps\./, ""));
        expect(dialog.querySelector("img")).toBeNull();
        const buttons = within(dialog).getAllByRole("button");
        fireEvent.click(buttons[buttons.length - 1]);
      }
      expect(seen).toEqual(["menu", "tables", "kitchen", "bills", "plugins"]);
    });

    it.each([
      [false, "supportDescription"],
      [true, "supportDescriptionNoAi"],
    ])("only offers the assistant when there is one (aiOff=%s)", (off, key) => {
      mockAiOff = off;
      startTour();
      const buttons = () => within(screen.getByRole("dialog")).getAllByRole("button");
      // The last button advances; the support step is the final one.
      for (let i = 0; i < 40 && !screen.queryByText(/tutorial\.supportTitle$/); i++) {
        const all = buttons();
        fireEvent.click(all[all.length - 1]);
      }
      expect(
        screen.getByText(new RegExp(`tutorial\\.${key}$`)),
      ).toBeInTheDocument();
    });
  });
});
