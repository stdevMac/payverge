/** @jest-environment jsdom */
/** On phones, Back closes the open menu and keeps the page behind it. */
import React from "react";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import DashboardLayout from "../DashboardLayout";

jest.mock("@/hooks/useMediaQuery", () => ({ useMediaQuery: () => true }));
jest.mock("../DashboardSidebar", () => ({
  __esModule: true,
  // Like the real one: choosing a section also closes the drawer.
  default: ({
    sidebarOpen,
    setSidebarOpen,
    setActiveTab,
    onOpenOpsAssistant,
  }: {
    sidebarOpen: boolean;
    setSidebarOpen: (open: boolean) => void;
    setActiveTab: (tab: string) => void;
    onOpenOpsAssistant?: () => void;
  }) =>
    sidebarOpen ? (
      <aside data-testid="drawer">
        <button
          onClick={() => {
            setActiveTab("bills");
            setSidebarOpen(false);
          }}
        >
          bills
        </button>
        <button onClick={() => setSidebarOpen(false)}>close</button>
        <button onClick={onOpenOpsAssistant}>assistant</button>
      </aside>
    ) : null,
}));
jest.mock("../sidebar/DrawerAccountLinks", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("../sidebar/MobileTodayBar", () => ({ MobileTodayBar: () => null }));
jest.mock("../operational-alerts/RecentAlertsPopover", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("../LegacyOfflineQueueNotice", () => ({
  LegacyOfflineQueueNotice: () => null,
}));
jest.mock("@/hooks/useInstance", () => ({
  useInstance: () => ({ instance: null, isOff: () => false }),
}));
jest.mock("@/components/opsAssistant/OpsAssistantWidget", () => ({
  __esModule: true,
  // Tells what lies over it when it is asked to open.
  default: ({ openSignal }: { openSignal?: number }) =>
    openSignal ? (
      <p>
        assistant{" "}
        {global.document.querySelector("[data-testid=drawer]")
          ? "behind"
          : "in front"}
      </p>
    ) : null,
}));
jest.mock("../commandPalette/CommandPaletteProvider", () => ({
  CommandPaletteProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useCommandPalette: () => ({ openPalette: () => {} }),
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ loading: false, isSuspended: false }),
}));
jest.mock("@/components/auth/AuthModal", () => ({ AuthModal: () => null }));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: () => {} }),
  getTranslation: (key: string) => key,
}));

function Shell() {
  const [open, setOpen] = React.useState(false);
  const [tab, setTab] = React.useState("kitchen");
  return (
    <DashboardLayout
      business={{ id: 1, name: "Test" } as never}
      loading={false}
      authLoading={false}
      error={null}
      activeTab={tab}
      // The router changes the address only after the new page has loaded.
      setActiveTab={(next) => {
        setTab(next);
        setTimeout(
          () => window.history.pushState({ page: next }, "", `/d?tab=${next}`),
          60,
        );
      }}
      sidebarOpen={open}
      setSidebarOpen={setOpen}
      isConnected
    >
      <p>page {tab}</p>
    </DashboardLayout>
  );
}

const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 500));
  });

const openDrawer = () => {
  window.history.pushState({ page: "overview" }, "", "/d");
  window.history.pushState({ page: "kitchen" }, "", "/d?tab=kitchen");
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Shell />
    </QueryClientProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: /openMenuAria/ }));
  expect(screen.getByTestId("drawer")).toBeInTheDocument();
};

it("Back closes the menu and stays on the page", async () => {
  openDrawer();
  act(() => window.history.back());
  await waitFor(() => expect(screen.queryByTestId("drawer")).toBeNull());
  await settle();
  expect(window.location.search).toBe("?tab=kitchen");
  expect(window.history.state).toEqual({ page: "kitchen" });
});

it("choosing a section opens it, and Back returns to the page before", async () => {
  openDrawer();
  fireEvent.click(screen.getByRole("button", { name: "bills" }));
  expect(screen.queryByTestId("drawer")).toBeNull();
  await settle();
  expect(screen.getByText("page bills")).toBeInTheDocument();
  expect(window.location.search).toBe("?tab=bills");
  act(() => window.history.back());
  await settle();
  expect(window.history.state).toEqual({ page: "kitchen" });
});

it("the assistant opens after the menu is gone", async () => {
  openDrawer();
  fireEvent.click(screen.getByRole("button", { name: "assistant" }));
  await settle();
  expect(screen.queryByTestId("drawer")).toBeNull();
  expect(screen.getByText("assistant in front")).toBeInTheDocument();
  expect(window.location.search).toBe("?tab=kitchen");
});
