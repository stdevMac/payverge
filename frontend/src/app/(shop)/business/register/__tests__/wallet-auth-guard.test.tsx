/** @jest-environment jsdom */
import React from "react";
import { render, screen, act } from "@testing-library/react";

const mockReplace = jest.fn();
let mockSearchParamsValue = new URLSearchParams();

jest.mock("next/navigation", () => ({
  useRouter: () => ({ replace: mockReplace, back: jest.fn(), push: jest.fn() }),
  useSearchParams: () => mockSearchParamsValue,
}));

// Bare Wagmi connection: wallet is connected, but there is NO backend session.
jest.mock("wagmi", () => ({
  useAccount: () => ({
    address: "0x1111111111111111111111111111111111111111",
    isConnected: true,
  }),
}));

// Session-less auth provider: a connected wallet does not equal a verified
// principal until SIWE/OAuth/email resolves a `user`.
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({
    isOAuthUser: false,
    isWeb3User: false,
    isStaffUser: false,
    oauthData: null,
    isLoading: false,
    isInitialized: true,
  }),
}));

jest.mock("@/store/useUserStore", () => {
  const setUser = jest.fn();
  return {
    useUserStore: Object.assign(
      () => ({ user: null }),
      { getState: () => ({ setUser }) },
    ),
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

import BusinessRegisterPage from "../page";

beforeEach(() => {
  mockReplace.mockClear();
  mockSearchParamsValue = new URLSearchParams();
  try {
    localStorage.clear();
  } catch {}
});

describe("business/register — a connected wallet is not a session", () => {
  it("still asks for an account, also from an old ?step=auth link", async () => {
    mockSearchParamsValue = new URLSearchParams("step=auth");
    await act(async () => {
      render(<BusinessRegisterPage />);
    });

    expect(screen.getByTestId("register-primary-cta")).toHaveTextContent(
      "businessRegister.navigation.createAccount",
    );
    expect(
      screen.queryByText("businessRegister.businessInfo.contact.title"),
    ).toBeNull();
  });
});
