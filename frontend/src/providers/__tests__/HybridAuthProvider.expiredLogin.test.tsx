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
const mockSetLocale = jest.fn();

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
  useRouter: () => ({ replace: mockReplace }),
  usePathname: () => mockPathname,
}));

jest.mock("@/i18n/OperatorLocaleProvider", () => ({
  useSimpleLocale: () => ({ setLocale: mockSetLocale }),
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

async function renderOwner(path = "/business/x/dashboard") {
  mockPathname = path;
  window.history.replaceState(null, "", path);
  render(
    <HybridAuthProvider>
      <div>child</div>
    </HybridAuthProvider>,
  );
  await settle();
}

async function settle() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

async function hintFromOtherTab(newValue: string | null) {
  act(() => {
    window.dispatchEvent(
      new StorageEvent("storage", { key: SESSION_HINT_KEY, newValue }),
    );
  });
  await settle();
}

function ownerSession() {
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
}

describe("HybridAuthProvider session death across tabs", () => {
  beforeEach(ownerSession);

  const modal = () => screen.queryByRole("button", { name: "log in" });

  it("marks the shared hint as expired, not as logged out", async () => {
    await renderOwner();
    act(() => {
      window.dispatchEvent(new CustomEvent("auth:session-expired"));
    });
    expect(localStorage.getItem(SESSION_HINT_KEY)).toBe("expired");
  });

  it("keeps the page of another tab and closes its prompt after a new login", async () => {
    await renderOwner();
    mockClearUser.mockClear();

    await hintFromOtherTab("expired");
    expect(modal()).toBeInTheDocument();
    expect(mockClearUser).not.toHaveBeenCalled();

    localStorage.setItem(SESSION_HINT_KEY, "1");
    await hintFromOtherTab("1");
    expect(modal()).toBeNull();

    // A later expiry in this tab is announced again.
    act(() => {
      window.dispatchEvent(new CustomEvent("auth:session-expired"));
    });
    expect(modal()).toBeInTheDocument();
  });

  it("still signs out when another tab logs out", async () => {
    await renderOwner();
    mockClearUser.mockClear();
    await hintFromOtherTab(null);
    expect(modal()).toBeNull();
    expect(mockClearUser).toHaveBeenCalled();
  });

  it("a new tab that finds the session dead does not log the others out", async () => {
    mockGetSessionInfo.mockResolvedValue({ authenticated: false });
    mockRefreshAuthSession.mockResolvedValue({
      ok: false,
      status: 401,
      alreadyRotated: false,
      sessionDead: true,
    });
    await renderOwner();
    expect(localStorage.getItem(SESSION_HINT_KEY)).toBe("expired");
  });

  it("does not try to refresh a session already known to be dead", async () => {
    localStorage.setItem(SESSION_HINT_KEY, "expired");
    mockGetSessionInfo.mockResolvedValue({ authenticated: false });
    await renderOwner();
    expect(mockGetSessionInfo).toHaveBeenCalled();
    expect(mockRefreshAuthSession).not.toHaveBeenCalled();
  });
});

describe("HybridAuthProvider saved language of an email account", () => {
  beforeEach(ownerSession);

  const profile = (language_selected?: string) =>
    mockGetCurrentUser.mockResolvedValue({
      id: 1,
      name: "Owner",
      email: "owner@example.com",
      role: "owner",
      language_selected,
    });

  it("is applied on a browser without its own pick", async () => {
    profile("es");
    await renderOwner();
    expect(mockSetLocale).toHaveBeenCalledWith("es");
    expect(mockSetUser).toHaveBeenCalledWith(
      expect.objectContaining({ language_selected: "es" }),
    );
  });

  it.each([
    ["the browser has a pick", "es", "en", "/dashboard"],
    ["nothing is saved", "", null, "/dashboard"],
    ["the backend does not send it", undefined, null, "/dashboard"],
    ["the page keeps its language in the address", "es", null, "/terms-and-conditions"],
  ])("is not applied when %s", async (_case, saved, stored, path) => {
    profile(saved);
    if (stored) localStorage.setItem("locale", stored);
    await renderOwner(path);
    expect(mockGetCurrentUser).toHaveBeenCalled();
    expect(mockSetLocale).not.toHaveBeenCalled();
  });
});
