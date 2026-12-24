/** @jest-environment jsdom */
import React from "react";
import { render, waitFor } from "@testing-library/react";

let mockSearch = "";
const mockReplace = jest.fn();
const mockToastError = jest.fn();
const mockRouter = { replace: mockReplace, push: jest.fn() };

jest.mock("next/navigation", () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => new URLSearchParams(mockSearch),
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: (...args: unknown[]) => mockToastError(...args) },
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isInitialized: true, isLoading: false }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/components/staff/StaffLogin", () => ({
  __esModule: true,
  default: () => null,
  readSignInLinkToken: () => null,
}));

import StaffLoginClient from "../StaffLoginClient";

describe("staff login ?staff_error=", () => {
  beforeEach(() => jest.clearAllMocks());

  it.each([
    ["not_found", "notFound"],
    ["inactive", "inactive"],
    ["cancelled", "cancelled"],
    ["state_expired", "stateExpired"],
    ["unverified_email", "unverifiedEmail"],
    ["membership_selection_required", "membershipSelection"],
    ["server_error", "generic"],
  ])("explains %s", async (code, key) => {
    mockSearch = `staff_error=${code}`;
    render(<StaffLoginClient />);
    await waitFor(() =>
      expect(mockToastError).toHaveBeenCalledWith(`staffLogin.errors.${key}`),
    );
    expect(mockReplace).toHaveBeenCalledWith("/staff/login");
  });
});
