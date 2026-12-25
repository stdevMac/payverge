/**
 * @jest-environment jsdom
 */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import { HybridAuthProvider, useAuth } from "../HybridAuthProvider";
import { SESSION_HINT_KEY, type RefreshAuthResult } from "@/utils/refreshAuth";

const mockRefreshAuthSession = jest.fn();
const mockGetSessionInfo = jest.fn();
const mockGetCurrentUser = jest.fn();
const mockSetUser = jest.fn();
const mockClearUser = jest.fn();

jest.mock("@/utils/refreshAuth", () => ({
  SESSION_HINT_KEY: "payverge_had_session",
  SESSION_HINT_EXPIRED: "expired",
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
  const useUserStore = Object.assign(
    () => ({ setUser: mockSetUser, clearUser: mockClearUser, user: null }),
    { getState: () => ({ user: null }) },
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

jest.mock("next/navigation", () => ({
  useRouter: () => ({ replace: jest.fn() }),
  usePathname: () => "/dashboard",
}));

jest.mock("@/i18n/OperatorLocaleProvider", () => ({
  useSimpleLocale: () => ({ setLocale: jest.fn() }),
}));

jest.mock("@/i18n/operatorLocaleBridge", () => ({
  resolveBackendLocaleSeed: () => null,
}));

jest.mock("@/api/users/profile", () => ({ getUserProfile: jest.fn() }));
jest.mock("@/api/staffProfile", () => ({ getStaffProfile: jest.fn() }));
jest.mock("@/api", () => ({ axiosInstance: { post: jest.fn() } }));
jest.mock("@/utils/staffAuth", () => ({ clearStaffSession: jest.fn() }));
let mockGuestRoute = false;
jest.mock("@/utils/guestRoute", () => ({ isGuestRoute: () => mockGuestRoute }));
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

const deadRefresh: RefreshAuthResult = {
  ok: false,
  status: 401,
  code: "AUTH_TOKEN_INVALID",
  alreadyRotated: false,
  sessionDead: true,
};

const rotatedRefresh: RefreshAuthResult = {
  ok: false,
  status: 401,
  code: "AUTH_REFRESH_ROTATED",
  alreadyRotated: true,
  sessionDead: false,
};

const transientRefresh: RefreshAuthResult = {
  ok: false,
  status: 503,
  alreadyRotated: false,
  sessionDead: false,
};

describe("HybridAuthProvider bootstrap refresh", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    localStorage.setItem(SESSION_HINT_KEY, "1");
    mockGetSessionInfo.mockResolvedValue({ authenticated: false });
  });

  afterEach(() => {
    localStorage.clear();
  });

  it("marks the session hint expired when bootstrap confirms the refresh session is dead", async () => {
    mockRefreshAuthSession.mockResolvedValue(deadRefresh);

    render(
      <HybridAuthProvider>
        <div>child</div>
      </HybridAuthProvider>,
    );

    await waitFor(() => expect(mockClearUser).toHaveBeenCalled());

    expect(mockRefreshAuthSession).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem(SESSION_HINT_KEY)).toBe("expired");
  });

  it("keeps the session hint and asks to sign in after an already-rotated bootstrap result", async () => {
    mockRefreshAuthSession.mockResolvedValue(rotatedRefresh);

    render(
      <HybridAuthProvider>
        <div>child</div>
      </HybridAuthProvider>,
    );

    await waitFor(() => expect(mockClearUser).toHaveBeenCalled());

    expect(mockRefreshAuthSession).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem(SESSION_HINT_KEY)).toBe("1");
  });

  function Probe() {
    const { isInitialized, isOAuthUser, sessionInfoError } = useAuth();
    return (
      <output>
        {isInitialized
          ? `error:${sessionInfoError} operator:${isOAuthUser}`
          : "loading"}
      </output>
    );
  }
  const renderProbe = () =>
    render(
      <HybridAuthProvider>
        <Probe />
      </HybridAuthProvider>,
    );
  const owner = {
    authenticated: true,
    type: "user",
    user_id: 5,
    email: "owner@example.com",
  };
  const guest = { authenticated: true, type: "customer", customer_id: 9 };

  it.each([
    ["rate limited", { ...transientRefresh, status: 429 }],
    ["503", transientRefresh],
    ["offline", { ...transientRefresh, status: 0 }],
  ])(
    "retries instead of signing out when the renewal is %s",
    async (_label, result) => {
      jest.useFakeTimers();
      try {
        mockGetCurrentUser.mockResolvedValue({ id: 5, email: owner.email });
        mockRefreshAuthSession
          .mockResolvedValueOnce(result)
          .mockImplementationOnce(async () => {
            mockGetSessionInfo.mockResolvedValue(owner);
            return { ok: true };
          });
        renderProbe();
        await act(async () => {
          await jest.advanceTimersByTimeAsync(0);
        });
        expect(screen.getByRole("status")).toHaveTextContent(
          "error:true operator:false",
        );
        expect(mockClearUser).not.toHaveBeenCalled();
        expect(localStorage.getItem(SESSION_HINT_KEY)).toBe("1");

        await act(async () => {
          await jest.advanceTimersByTimeAsync(5_000);
        });
        expect(screen.getByRole("status")).toHaveTextContent(
          "error:false operator:true",
        );
      } finally {
        jest.useRealTimers();
      }
    },
  );

  it("stays anonymous without a session hint", async () => {
    localStorage.clear();
    renderProbe();
    await waitFor(() => expect(mockClearUser).toHaveBeenCalled());
    expect(mockRefreshAuthSession).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent(
      "error:false operator:false",
    );
  });

  it("renews the operator session when only the guest cookie is left", async () => {
    mockGetSessionInfo.mockResolvedValueOnce(guest).mockResolvedValue(owner);
    mockGetCurrentUser.mockResolvedValue({ id: 5, email: owner.email });
    mockRefreshAuthSession.mockResolvedValue({ ok: true });
    renderProbe();
    await waitFor(() =>
      expect(screen.getByRole("status")).toHaveTextContent(
        "error:false operator:true",
      ),
    );
  });

  it("keeps the guest session when there is no operator session to renew", async () => {
    mockGetSessionInfo.mockResolvedValue(guest);
    mockRefreshAuthSession.mockResolvedValue(deadRefresh);
    renderProbe();
    await waitFor(() =>
      expect(screen.getByRole("status")).toHaveTextContent(
        "error:false operator:false",
      ),
    );
    expect(mockRefreshAuthSession).toHaveBeenCalledTimes(1);
    const { axiosInstance } = jest.requireMock("@/api");
    expect(axiosInstance.post).not.toHaveBeenCalled();
  });

  it("does not renew an operator session on a guest page", async () => {
    mockGuestRoute = true;
    try {
      mockGetSessionInfo.mockResolvedValue(guest);
      renderProbe();
      await waitFor(() =>
        expect(screen.getByRole("status")).toHaveTextContent("error:false"),
      );
      expect(mockRefreshAuthSession).not.toHaveBeenCalled();
    } finally {
      mockGuestRoute = false;
    }
  });

  it("forgets the assistant conversation when another tab signs out", async () => {
    mockGetSessionInfo.mockResolvedValue(owner);
    mockGetCurrentUser.mockResolvedValue({ id: 5, email: owner.email });
    renderProbe();
    await waitFor(() =>
      expect(screen.getByRole("status")).toHaveTextContent("operator:true"),
    );
    sessionStorage.setItem("payverge_ops_session_7_user:5", '{"threadId":1}');
    sessionStorage.setItem("payverge_director_handoff_7", '{"prompt":"x"}');
    sessionStorage.setItem("unrelated", "keep");
    act(() => {
      window.dispatchEvent(
        new StorageEvent("storage", { key: SESSION_HINT_KEY, newValue: null }),
      );
    });
    expect(Object.keys(sessionStorage)).toEqual(["unrelated"]);
    sessionStorage.clear();
  });
});
