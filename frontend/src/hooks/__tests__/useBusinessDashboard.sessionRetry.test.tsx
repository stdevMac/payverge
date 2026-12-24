/**
 * @jest-environment jsdom
 */
import React from "react";
import { act, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import AuthGate from "@/components/auth/AuthGate";
import { useBusinessDashboard } from "@/hooks/useBusinessDashboard";
import { HybridAuthProvider } from "@/providers/HybridAuthProvider";
import { SESSION_HINT_KEY, type RefreshAuthResult } from "@/utils/refreshAuth";

const mockRefreshAuthSession = jest.fn();
const mockGetSessionInfo = jest.fn();
const mockGetCurrentUser = jest.fn();

jest.mock("@/utils/refreshAuth", () => ({
  SESSION_HINT_KEY: "payverge_had_session",
  refreshAuthSession: (...args: unknown[]) => mockRefreshAuthSession(...args),
}));

jest.mock("@/api/auth/sessionInfo", () => ({
  getSessionInfo: (...args: unknown[]) => mockGetSessionInfo(...args),
}));

jest.mock("@/api/auth", () => ({
  getCurrentUser: (...args: unknown[]) => mockGetCurrentUser(...args),
  authAPI: {
    getWalletChallenge: jest.fn(),
    linkWallet: jest.fn(),
    unlinkWallet: jest.fn(),
  },
}));

jest.mock("@/store/useUserStore", () => {
  const state = { setUser: jest.fn(), clearUser: jest.fn(), user: null };
  const useUserStore = Object.assign(
    (selector?: (s: typeof state) => unknown) =>
      selector ? selector(state) : state,
    { getState: () => state },
  );
  return { useUserStore };
});

jest.mock("@/providers/walletBridgeStore", () => ({
  useWalletBridge: () => ({
    available: true,
    address: undefined,
    isConnected: false,
    chainId: 1,
    signMessageAsync: jest.fn(),
  }),
}));

const mockRouter = { replace: jest.fn() };
jest.mock("next/navigation", () => ({
  useRouter: () => mockRouter,
  usePathname: () => "/business/1/dashboard",
  useSearchParams: () => new URLSearchParams(),
}));

jest.mock("@/i18n/OperatorLocaleProvider", () => ({
  useSimpleLocale: () => ({ setLocale: jest.fn(), locale: "en" }),
}));

jest.mock("@/i18n/operatorLocaleBridge", () => ({
  resolveBackendLocaleSeed: () => null,
}));

jest.mock("@/api/users/profile", () => ({ getUserProfile: jest.fn() }));
jest.mock("@/api/staffProfile", () => ({ getStaffProfile: jest.fn() }));
jest.mock("@/api", () => ({ axiosInstance: { post: jest.fn() } }));
jest.mock("@/utils/staffAuth", () => ({ clearStaffSession: jest.fn() }));
jest.mock("@/utils/guestRoute", () => ({ isGuestRoute: () => false }));
jest.mock("@/utils/safeRedirect", () => ({ isSafeRedirectUrl: () => false }));
jest.mock("@/utils/walletAuth", () => ({ buildWalletAuthMessage: jest.fn() }));
jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));
jest.mock("@/utils/logger", () => ({ logger: { debug: jest.fn() } }));
jest.mock("@/lib/sentry/reporting", () => ({
  clearSentryIdentity: jest.fn(),
  setSentryIdentity: jest.fn(),
}));
jest.mock("@/utils/cache", () => ({
  apiCache: { setFingerprint: jest.fn(), clear: jest.fn(), endSession: jest.fn() },
}));

jest.mock("@/components/auth/VerifyEmailBanner", () => () => null);
jest.mock("@/components/auth/SessionTimeoutWarning", () => () => null);

jest.mock("wagmi", () => ({
  useAccount: () => ({ address: undefined, isConnected: false }),
}));
const mockGetBusiness = jest.fn();
jest.mock("@/api/business", () => ({
  getBusiness: (...args: unknown[]) => mockGetBusiness(...args),
}));

const unclear: RefreshAuthResult = {
  ok: false,
  status: 429,
  alreadyRotated: false,
  sessionDead: false,
};
const dead: RefreshAuthResult = { ...unclear, status: 401, sessionDead: true };
const rotated: RefreshAuthResult = {
  ...unclear,
  status: 401,
  alreadyRotated: true,
};
const owner = {
  authenticated: true,
  type: "user",
  user_id: 5,
  email: "owner@example.com",
};

function VenuePage() {
  const { business, error, loading } = useBusinessDashboard("1");
  return <output>{loading ? "loading" : (error ?? business?.name)}</output>;
}

// In steps, because React runs effects only when an act() ends.
async function advance(ms: number, steps = 4) {
  for (let i = 0; i < steps; i += 1) {
    await act(async () => {
      await jest.advanceTimersByTimeAsync(ms / steps);
    });
  }
}

async function renderVenue(gated = true) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <HybridAuthProvider>
        {gated ? (
          <AuthGate>
            <VenuePage />
          </AuthGate>
        ) : (
          <VenuePage />
        )}
      </HybridAuthProvider>
    </QueryClientProvider>,
  );
  await advance(0, 1);
}

describe("venue dashboard after an unclear session renewal", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    jest.clearAllMocks();
    localStorage.clear();
    localStorage.setItem(SESSION_HINT_KEY, "1");
    mockRefreshAuthSession.mockReset();
    mockGetSessionInfo.mockReset().mockResolvedValue({ authenticated: false });
    mockGetCurrentUser.mockResolvedValue({ id: 5, email: owner.email });
    mockGetBusiness.mockResolvedValue({ id: 1, name: "My venue" });
  });

  afterEach(() => {
    jest.useRealTimers();
    localStorage.clear();
  });

  it("keeps loading, then shows the venue once a retry succeeds", async () => {
    mockRefreshAuthSession
      .mockResolvedValueOnce(unclear)
      .mockResolvedValueOnce(unclear)
      .mockImplementation(async () => {
        mockGetSessionInfo.mockResolvedValue(owner);
        return { ok: true };
      });
    await renderVenue();
    expect(screen.getByRole("status")).toHaveTextContent("loading");
    expect(mockGetBusiness).not.toHaveBeenCalled();

    await advance(60_000);
    expect(mockGetBusiness).toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent("My venue");
    expect(mockRouter.replace).not.toHaveBeenCalled();
  });

  it.each([
    ["dead", dead],
    ["already rotated", rotated],
  ])("asks to sign in when a retry finds the session %s", async (_l, result) => {
    mockRefreshAuthSession
      .mockResolvedValueOnce(unclear)
      .mockResolvedValue(result);
    await renderVenue();
    await advance(60_000);
    expect(mockRouter.replace).toHaveBeenCalledWith(
      expect.stringMatching(/^\/dashboard\?/),
    );
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("asks to sign in when another tab signs out meanwhile", async () => {
    mockRefreshAuthSession.mockResolvedValue(unclear);
    await renderVenue();
    expect(mockRouter.replace).not.toHaveBeenCalled();
    localStorage.removeItem(SESSION_HINT_KEY);
    act(() => {
      window.dispatchEvent(
        new StorageEvent("storage", { key: SESSION_HINT_KEY, newValue: null }),
      );
    });
    expect(mockRouter.replace).toHaveBeenCalled();
  });

  it("loads the venue when someone signs in after the sign-in message", async () => {
    mockRefreshAuthSession.mockResolvedValue(dead);
    await renderVenue(false);
    expect(screen.getByRole("status")).toHaveTextContent(
      "auth:signin-required",
    );
    mockGetSessionInfo.mockResolvedValue(owner);
    act(() => {
      window.dispatchEvent(
        new StorageEvent("storage", { key: SESSION_HINT_KEY, newValue: "1" }),
      );
    });
    await advance(100);
    expect(screen.getByRole("status")).toHaveTextContent("My venue");
  });
});
