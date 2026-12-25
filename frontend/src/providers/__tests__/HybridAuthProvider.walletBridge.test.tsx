/**
 * @jest-environment jsdom
 *
 * wagmi only mounts in the (shop) layout, so HybridAuthProvider reads wallet
 * state from the wallet bridge store. Where the bridge is unavailable (diner
 * routes, wagmi still reconnecting) a wallet session must survive: unknown is
 * not "disconnected". Where the bridge reports a real disconnect, the wallet
 * session is still torn down.
 */
import React from "react";
import { act, render, waitFor } from "@testing-library/react";
import { HybridAuthProvider, useAuth } from "../HybridAuthProvider";

const mockGetSessionInfo = jest.fn();
const mockGetUserProfile = jest.fn();
const mockClearUser = jest.fn();
const mockSetUser = jest.fn();
const mockRefreshAuthSession = jest.fn();
const mockAxiosPost = jest.fn();

jest.mock("@/utils/refreshAuth", () => ({
  SESSION_HINT_KEY: "payverge_had_session",
  SESSION_HINT_EXPIRED: "expired",
  refreshAuthSession: (...args: unknown[]) => mockRefreshAuthSession(...args),
}));

jest.mock("@/api/auth/sessionInfo", () => ({
  getSessionInfo: (...args: unknown[]) => mockGetSessionInfo(...args),
}));

jest.mock("@/api/auth", () => ({
  getCurrentUser: jest.fn(),
  authAPI: {
    getWalletChallenge: jest.fn(),
    linkWallet: jest.fn(),
    unlinkWallet: jest.fn(),
  },
}));

jest.mock("@/api/staffProfile", () => ({
  getStaffProfile: jest.fn(),
}));

jest.mock("@/utils/staffAuth", () => ({
  clearStaffSession: jest.fn(),
}));

jest.mock("@/store/useUserStore", () => {
  const useUserStore = Object.assign(
    () => ({ setUser: mockSetUser, clearUser: mockClearUser, user: null }),
    { getState: () => ({ user: null }) },
  );
  return { useUserStore };
});

let mockBridge = {
  available: false,
  address: undefined as `0x${string}` | undefined,
  isConnected: false,
  chainId: undefined as number | undefined,
  signMessageAsync: null as null | jest.Mock,
  connectWallet: null as null | jest.Mock,
};
jest.mock("@/providers/walletBridgeStore", () => ({
  useWalletBridge: () => mockBridge,
}));

jest.mock("next/navigation", () => ({
  useRouter: () => ({ replace: jest.fn() }),
  usePathname: () => "/business/1/dashboard",
}));

jest.mock("@/i18n/OperatorLocaleProvider", () => ({
  useSimpleLocale: () => ({ setLocale: jest.fn() }),
}));

jest.mock("@/i18n/operatorLocaleBridge", () => ({
  resolveBackendLocaleSeed: () => null,
}));

jest.mock("@/api/users/profile", () => ({
  getUserProfile: (...args: unknown[]) => mockGetUserProfile(...args),
}));

jest.mock("@/api", () => ({
  axiosInstance: {
    post: (...args: unknown[]) => mockAxiosPost(...args),
  },
}));

jest.mock("@/api/tools/instance", () => ({
  axiosInstance: { post: jest.fn() },
}));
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
jest.mock("@/utils/tokenRefresh", () => ({
  startTokenRefreshTimer: () => () => undefined,
}));
jest.mock("@/components/auth/VerifyEmailBanner", () => () => null);
jest.mock("@/components/auth/SessionTimeoutWarning", () => () => null);

function AuthProbe({
  onReady,
}: {
  onReady: (auth: ReturnType<typeof useAuth>) => void;
}) {
  const auth = useAuth();
  React.useEffect(() => {
    onReady(auth);
  }, [auth, onReady]);
  return null;
}

async function bootWalletSession() {
  mockGetSessionInfo.mockResolvedValue({
    authenticated: true,
    type: "web3",
    address: "0xabc123",
  });
  mockGetUserProfile.mockResolvedValue({ id: 7, address: "0xabc123" });
  const latest: { current: ReturnType<typeof useAuth> | null } = {
    current: null,
  };
  render(
    <HybridAuthProvider>
      <AuthProbe
        onReady={(a) => {
          latest.current = a;
        }}
      />
    </HybridAuthProvider>,
  );
  await waitFor(() => expect(latest.current?.isInitialized).toBe(true));
  await waitFor(() =>
    expect(mockGetUserProfile).toHaveBeenCalledWith("0xabc123"),
  );
  return latest;
}

describe("HybridAuthProvider wallet bridge", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    localStorage.setItem("payverge_had_session", "1");
    mockRefreshAuthSession.mockResolvedValue({ ok: true });
    mockAxiosPost.mockResolvedValue({ data: {} });
  });

  afterEach(() => {
    localStorage.clear();
  });

  it("keeps a wallet session when no wallet stack is mounted", async () => {
    mockBridge = {
      available: false,
      address: undefined,
      isConnected: false,
      chainId: undefined,
      signMessageAsync: null,
      connectWallet: null,
    };
    await bootWalletSession();
    // Let the disconnect and login-state effects settle.
    await new Promise((resolve) => setTimeout(resolve, 200));

    expect(mockAxiosPost).not.toHaveBeenCalledWith(
      "/auth/logout",
      expect.anything(),
    );
    expect(mockClearUser).not.toHaveBeenCalled();
    expect(localStorage.getItem("payverge_had_session")).toBe("1");
  });

  it("still clears a wallet session on a real wallet disconnect", async () => {
    mockBridge = {
      available: true,
      address: undefined,
      isConnected: false,
      chainId: 1,
      signMessageAsync: jest.fn(),
      connectWallet: null,
    };
    await bootWalletSession();

    await waitFor(() => expect(mockClearUser).toHaveBeenCalled());
  });

  describe("signInWithWallet", () => {
    async function bootSignedOut() {
      localStorage.clear();
      mockGetSessionInfo.mockResolvedValue({ authenticated: false });
      mockGetUserProfile.mockResolvedValue({ id: 7, address: "0xabc123" });
      const latest: { current: ReturnType<typeof useAuth> | null } = {
        current: null,
      };
      render(
        <HybridAuthProvider>
          <AuthProbe
            onReady={(a) => {
              latest.current = a;
            }}
          />
        </HybridAuthProvider>,
      );
      await waitFor(() => expect(latest.current?.isInitialized).toBe(true));
      return latest;
    }

    it("still opens the wallet while the browser blocks site data", async () => {
      const connectWallet = jest.fn().mockRejectedValue(new Error("closed"));
      mockBridge = {
        available: true,
        address: undefined,
        isConnected: false,
        chainId: undefined,
        signMessageAsync: jest.fn(),
        connectWallet,
      };
      const auth = await bootSignedOut();
      const spies = (["getItem", "setItem", "removeItem"] as const).map((name) =>
        jest.spyOn(Storage.prototype, name).mockImplementation(() => {
          throw new DOMException("denied", "SecurityError");
        }),
      );
      try {
        await expect(auth.current!.signInWithWallet!()).rejects.toThrow("closed");
        expect(connectWallet).toHaveBeenCalled();
      } finally {
        spies.forEach((spy) => spy.mockRestore());
      }
    });

    it("is not offered where no wallet stack is mounted", async () => {
      mockBridge = {
        available: false,
        address: undefined,
        isConnected: false,
        chainId: undefined,
        signMessageAsync: null,
        connectWallet: null,
      };
      const auth = await bootSignedOut();
      expect(auth.current!.signInWithWallet).toBeNull();
    });

    it("connects, signs once, and can be retried after a refusal", async () => {
      const sign = jest
        .fn()
        .mockRejectedValueOnce(new Error("rejected"))
        .mockResolvedValue("0xsig");
      const connect = jest.fn(async () => {
        mockBridge = { ...mockBridge, address: "0xabc123", isConnected: true };
        return { address: "0xabc123", chainId: 8453 };
      });
      mockBridge = {
        available: true,
        address: undefined,
        isConnected: false,
        chainId: 8453,
        signMessageAsync: sign,
        connectWallet: connect,
      };
      mockAxiosPost.mockImplementation((url: string) =>
        Promise.resolve({
          data:
            url === "/auth/challenge"
              ? { challenge: "nonce" }
              : { success: true, token: "t" },
        }),
      );
      const auth = await bootSignedOut();

      await act(async () => {
        await expect(auth.current!.signInWithWallet!()).rejects.toThrow(
          "rejected",
        );
      });
      expect(localStorage.getItem("payverge_had_session")).toBeNull();

      expect(connect).toHaveBeenCalledTimes(1);
      await act(async () => {
        await auth.current!.signInWithWallet!("invite-1");
      });
      expect(sign).toHaveBeenCalledTimes(2);
      expect(mockAxiosPost).toHaveBeenLastCalledWith(
        "/auth/signin",
        expect.objectContaining({
          signature: "0xsig",
          invite_code: "invite-1",
        }),
        expect.anything(),
      );
      expect(localStorage.getItem("payverge_had_session")).toBe("1");
      expect(mockGetUserProfile).toHaveBeenCalledWith("0xabc123");
    });

    it("rejects when the profile cannot be loaded, and a retry succeeds", async () => {
      mockBridge = {
        available: true,
        address: "0xabc123",
        isConnected: true,
        chainId: 8453,
        signMessageAsync: jest.fn().mockResolvedValue("0xsig"),
        connectWallet: jest.fn(),
      };
      mockAxiosPost.mockImplementation((url: string) =>
        Promise.resolve({
          data:
            url === "/auth/challenge"
              ? { challenge: "nonce" }
              : { success: true, token: "t" },
        }),
      );
      const auth = await bootSignedOut();
      // getUserProfile resolves null on any request failure.
      mockGetUserProfile.mockResolvedValue(null);
      await act(async () => {
        await expect(auth.current!.signInWithWallet!()).rejects.toThrow(
          "profile",
        );
      });
      expect(mockSetUser).not.toHaveBeenCalled();

      mockGetUserProfile.mockResolvedValue({ id: 7, address: "0xabc123" });
      await act(async () => {
        await auth.current!.signInWithWallet!();
      });
      expect(mockSetUser).toHaveBeenCalledWith({ id: 7, address: "0xabc123" });
    });
  });
});
