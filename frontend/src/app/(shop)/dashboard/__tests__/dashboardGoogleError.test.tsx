/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { getMyBusinesses } from "@/api/business";

// Google sends every failed sign-in back to /dashboard?auth_error=<code>; the
// page must say what happened instead of showing a silent sign-in form.

const mockToastError = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: (...args: unknown[]) => mockToastError(...args) },
}));
jest.mock("@/components/auth/AuthModal", () => ({
  AuthModal: ({
    isOpen,
    initialError,
  }: {
    isOpen: boolean;
    initialError?: string;
  }) => (isOpen ? <div role="alert">{initialError}</div> : null),
}));

const mockRouterReplace = jest.fn();
let mockSearch = "";

jest.mock("next/navigation", () => ({
  useRouter: () => ({
    replace: mockRouterReplace,
    back: jest.fn(),
    push: jest.fn(),
  }),
  useSearchParams: () => new URLSearchParams(mockSearch),
}));

jest.mock("wagmi", () => ({
  useAccount: () => ({ address: null, isConnected: false }),
}));

let mockAuth: Record<string, unknown> = {};
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => mockAuth,
}));

jest.mock("@/store/useUserStore", () => ({
  useUserStore: Object.assign(() => ({ user: null }), {
    getState: () => ({ setUser: jest.fn() }),
  }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/hooks/useAnalytics", () => ({
  usePageTracking: () => undefined,
  useClickTracking: () => jest.fn(),
  useConversionTracking: () => jest.fn(),
}));

// The real hook sends a request; its failure toast would be counted below.
jest.mock("@/hooks/useInstance", () => ({
  useInstance: () => ({ instance: null, isOff: () => false }),
}));
jest.mock("@/api/business", () => ({ getMyBusinesses: jest.fn() }));

jest.mock("@/api/analytics", () => ({
  __esModule: true,
  analyticsApi: {
    getDashboardSummary: jest.fn().mockResolvedValue({}),
    getDashboardSummaries: jest.fn().mockResolvedValue({}),
    getTimeseries: jest.fn().mockResolvedValue({ buckets: [] }),
  },
}));

import DashboardPage from "../page";

const mockGetMyBusinesses = getMyBusinesses as jest.Mock;

function renderDashboard() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <DashboardPage />
    </QueryClientProvider>,
  );
}

const ownerSession = {
  isOAuthUser: true,
  isWeb3User: false,
  isStaffUser: false,
  isInitialized: true,
  oauthData: { email: "owner@example.com" },
  sessionInfoError: null,
  staffData: null,
};

describe("dashboard ?auth_error=", () => {
  beforeEach(() => {
    mockToastError.mockReset();
    mockGetMyBusinesses.mockReset().mockResolvedValue([]);
  });

  it.each([
    ["registration_closed", "registrationClosed"],
    ["email_unproven", "emailUnproven"],
    ["writes_paused", "writesPaused"],
    ["something_new", "serverError"],
  ])("opens the sign-in dialog explaining %s", async (code, key) => {
    mockSearch = `auth_error=${code}&lang=es`;
    window.history.replaceState(null, "", `/dashboard?${mockSearch}`);
    mockAuth = { ...ownerSession, isOAuthUser: false, oauthData: null };
    renderDashboard();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      `authModal.googleErrors.${key}`,
    );
    expect(window.location.search).toBe("?lang=es");
  });

  it("uses a toast when a session already exists", async () => {
    mockSearch = "auth_error=cancelled";
    window.history.replaceState(null, "", `/dashboard?${mockSearch}`);
    mockAuth = ownerSession;
    renderDashboard();
    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith(
        "authModal.googleErrors.cancelled",
      ),
    );
    expect(mockToastError).toHaveBeenCalledTimes(1);
  });
});
