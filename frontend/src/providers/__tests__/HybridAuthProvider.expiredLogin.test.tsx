/**
 * @jest-environment jsdom
 */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { HybridAuthProvider } from "../HybridAuthProvider";
import { SESSION_HINT_KEY } from "@/utils/refreshAuth";

const mockReplace = jest.fn();
let mockPathname = "/dashboard";
const mockRefreshAuthSession = jest.fn();
const mockGetSessionInfo = jest.fn();
const mockGetCurrentUser = jest.fn();
const mockSetUser = jest.fn();
const mockClearUser = jest.fn();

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
  useRouter: () => ({ replace: mockReplace }),
  usePathname: () => mockPathname,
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
const mockRedirectToStaffLogin = jest.fn();
jest.mock("@/utils/staffAuth", () => ({
  clearStaffSession: jest.fn(),
  redirectToStaffLogin: (...args: unknown[]) =>
    mockRedirectToStaffLogin(...args),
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

jest.mock("@/components/auth/VerifyEmailBanner", () => () => null);
jest.mock("@/components/auth/SessionTimeoutWarning", () =>
  function MockSessionTimeoutWarning({
    isExpired,
    onLogin,
  }: {
    isExpired: boolean;
    onLogin: () => void;
  }) {
    return isExpired ? <button onClick={onLogin}>log in</button> : null;
  },
);

// "/" is the venue's public page, so an expired operator session must lead to
// the sign-in page and back to where the operator was.
describe("HybridAuthProvider login after an expired session", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    localStorage.setItem(SESSION_HINT_KEY, "1");
    const owner = { email: "owner@example.com", role: "owner" };
    mockGetSessionInfo.mockResolvedValue({
      authenticated: true,
      type: "user",
      user_id: 1,
      email_verified: true,
      ...owner,
    });
    mockGetCurrentUser.mockResolvedValue({ id: 1, name: "Owner", ...owner });
  });

  it.each([
    ["/dashboard", "", "/dashboard"],
    [
      "/business/x/dashboard",
      "?tab=bills",
      "/dashboard?redirect=%2Fbusiness%2Fx%2Fdashboard%3Ftab%3Dbills",
    ],
  ])("from %s%s goes to %s", async (path, search, expected) => {
    mockPathname = path;
    window.history.replaceState(null, "", `${path}${search}`);
    render(
      <HybridAuthProvider>
        <div>child</div>
      </HybridAuthProvider>,
    );
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    act(() => {
      window.dispatchEvent(new CustomEvent("auth:session-expired"));
    });
    fireEvent.click(await screen.findByRole("button", { name: "log in" }));
    expect(mockReplace).toHaveBeenCalledWith(expected);
  });

  it.each(["/business/cafe/dashboard", "/es/staff/home"])(
    "sends staff on %s to the staff sign-in and back",
    async (path) => {
      mockPathname = path;
      window.history.replaceState(null, "", path);
      mockGetSessionInfo.mockResolvedValue({
        authenticated: true,
        type: "staff",
        staff_id: 7,
        email: "server@example.com",
        role: "server",
        business_id: 99,
      });
      render(
        <HybridAuthProvider>
          <div>child</div>
        </HybridAuthProvider>,
      );
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
      });
      act(() => {
        window.dispatchEvent(new CustomEvent("auth:session-expired"));
      });
      fireEvent.click(await screen.findByRole("button", { name: "log in" }));
      expect(mockRedirectToStaffLogin).toHaveBeenCalledWith(path);
      // Clearing the principal first would let AuthGate redirect to /dashboard.
      expect(mockReplace).not.toHaveBeenCalled();
    },
  );
});
