/** @jest-environment jsdom */
import React from "react";
import { render, screen, act } from "@testing-library/react";

// --- Mocks ---
// Names MUST start with `mock` so jest.mock() factories can reference them
// (Jest hoists mocks above the file; only mock-prefixed identifiers are allowed
// to be referenced from inside the factory).
const mockReplace = jest.fn();
const mockPush = jest.fn();
let mockSearchParamsValue = new URLSearchParams();

const mockRouter = { replace: mockReplace, back: jest.fn(), push: mockPush };

jest.mock("next/navigation", () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParamsValue,
}));

jest.mock("wagmi", () => ({
  useAccount: () => ({ address: undefined, isConnected: false }),
}));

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

// Import under test AFTER mocks
import BusinessRegisterPage from "../page";

beforeEach(() => {
  mockReplace.mockClear();
  mockPush.mockClear();
  mockSearchParamsValue = new URLSearchParams();
  try {
    localStorage.clear();
  } catch {}
});

describe("business/register URL contract", () => {
  it.each(["", "step=business", "step=auth", "step=plan&plan=ai_pro", "step=bogus"])(
    "opens the one form for ?%s and leaves the URL alone",
    async (query) => {
      mockSearchParamsValue = new URLSearchParams(query);
      await act(async () => {
        render(<BusinessRegisterPage />);
      });
      expect(
        screen.getByRole("heading", {
          level: 1,
          name: "businessRegister.businessInfo.title",
        }),
      ).toBeInTheDocument();
      expect(mockPush).not.toHaveBeenCalled();
      expect(mockReplace).not.toHaveBeenCalled();
    },
  );
});
