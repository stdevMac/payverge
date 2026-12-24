/** @jest-environment jsdom */
import React from "react";
import { render, screen, act, fireEvent } from "@testing-library/react";

const mockRouter = { replace: jest.fn(), back: jest.fn(), push: jest.fn() };
jest.mock("next/navigation", () => ({
  useRouter: () => mockRouter,
  useSearchParams: () =>
    new URLSearchParams("new=1&step=business"),
}));

jest.mock("wagmi", () => ({
  useAccount: () => ({ address: "0x1111111111111111111111111111111111111111", isConnected: true }),
}));

// An owner signed in with a wallet that is still connected.
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({
    isOAuthUser: false,
    web3User: { address: "0x1111111111111111111111111111111111111111" },
    isWeb3User: true,
    isStaffUser: false,
    oauthData: null,
    isLoading: false,
    isInitialized: true,
  }),
}));

jest.mock("@/store/useUserStore", () => {
  const setUser = jest.fn();
  return {
    useUserStore: Object.assign(() => ({ user: null }), {
      getState: () => ({ setUser }),
    }),
  };
});

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/hooks/useAnalytics", () => ({
  usePageTracking: () => undefined,
  useClickTracking: () => jest.fn(),
  useConversionTracking: () => jest.fn(),
}));

jest.mock("@/api/users/profile", () => ({
  getUserProfile: jest.fn().mockResolvedValue(null),
}));

jest.mock("../_stepValidation", () => ({
  isBusinessStepComplete: () => true,
  isValidEmail: () => true,
}));

jest.mock("@/components/auth/AuthModal", () => ({
  AuthModal: ({ isOpen }: { isOpen: boolean }) =>
    isOpen ? <div data-testid="auth-modal-open" /> : null,
}));

const mockCreateBusiness = jest.fn();
const mockGetMyBusinesses = jest.fn().mockResolvedValue([]);
jest.mock("@/api/business", () => ({
  createBusiness: (...args: unknown[]) => mockCreateBusiness(...args),
  getMyBusinesses: (...args: unknown[]) => mockGetMyBusinesses(...args),
}));

import BusinessRegisterPage from "../page";

beforeEach(() => {
  jest.clearAllMocks();
  try {
    localStorage.clear();
    sessionStorage.clear();
  } catch {}
});

describe("business/register with a connected wallet", () => {
  it("creates the venue without payout wallets the owner never saw", async () => {
    mockCreateBusiness.mockResolvedValue({ id: 7 });
    await act(async () => {
      render(<BusinessRegisterPage />);
    });

    await act(async () => {
      fireEvent.click(screen.getByText("businessRegister.navigation.submit"));
    });

    expect(mockCreateBusiness).toHaveBeenCalledTimes(1);
    expect(mockCreateBusiness.mock.calls[0][0]).toMatchObject({
      settlement_address: "",
      tipping_address: "",
    });
  });
});
