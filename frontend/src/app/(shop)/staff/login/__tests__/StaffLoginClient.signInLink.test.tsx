/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const mockReplace = jest.fn();
const mockPush = jest.fn();
const mockRouter = { replace: mockReplace, push: mockPush };
const mockSearchParams = new URLSearchParams();
const mockOpenAsNewSession = jest.fn();
const mockRefreshStaffData = jest.fn();
let mockAuth: Record<string, unknown>;

jest.mock("next/navigation", () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParams,
}));
jest.mock("@/providers/HybridAuthProvider", () => ({ useAuth: () => mockAuth }));
jest.mock("@/utils/staffAuth", () => ({
  setStaffData: jest.fn(),
  openAsNewSession: (path: string) => mockOpenAsNewSession(path),
}));
const mockRelease = jest.fn();
jest.mock("@/utils/releasePushSubscription", () => ({
  releasePushSubscription: () => mockRelease(),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/api/staff", () => ({
  redeemStaffSignInLink: jest.fn(),
  isMembershipSelectionResponse: () => false,
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: jest.fn(), success: jest.fn() },
  toast: { error: jest.fn(), success: jest.fn() },
}));

import StaffLoginClient from "../StaffLoginClient";
import * as StaffAPI from "@/api/staff";

const redeem = StaffAPI.redeemStaffSignInLink as jest.Mock;
const linkButton = () =>
  screen.getByRole("button", { name: "staffLogin.steps.link.button" });

describe("staff sign-in link on a device that is already signed in", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockAuth = {
      refreshStaffData: mockRefreshStaffData,
      isInitialized: true,
      isLoading: false,
      isStaffUser: true,
      isOAuthUser: false,
      isWeb3User: false,
    };
    window.history.replaceState({}, "", "/staff/login#staff_sign_in=3.abc");
  });

  it("keeps the link screen and starts the new session with a full page load", async () => {
    redeem.mockResolvedValue({ staff: { id: 7, name: "Dana" } });
    render(<StaffLoginClient />);

    expect(window.location.hash).toBe("");
    expect(mockReplace).not.toHaveBeenCalled();
    fireEvent.click(linkButton());
    await waitFor(() =>
      expect(mockOpenAsNewSession).toHaveBeenCalledWith("/staff/home"),
    );
    expect(redeem).toHaveBeenCalledWith("3.abc");
    expect(mockReplace).not.toHaveBeenCalled();
    expect(mockPush).not.toHaveBeenCalled();
  });

  it("stops the previous person's notices and forgets their assistant first", async () => {
    window.sessionStorage.setItem("payverge_director_handoff_4", "their words");
    let released = () => {};
    mockRelease.mockReturnValueOnce(
      new Promise<void>((resolve) => {
        released = resolve;
      }),
    );
    redeem.mockResolvedValue({ staff: { id: 7, name: "Dana" } });
    render(<StaffLoginClient />);
    fireEvent.click(linkButton());
    await waitFor(() => expect(mockRelease).toHaveBeenCalledTimes(1));
    expect(mockOpenAsNewSession).not.toHaveBeenCalled();
    released();
    await waitFor(() => expect(mockOpenAsNewSession).toHaveBeenCalled());
    expect(window.sessionStorage.length).toBe(0);
  });

  it("goes back to the existing session when the person leaves the link screen", async () => {
    render(<StaffLoginClient />);
    fireEvent.click(
      screen.getByRole("button", { name: "staffLogin.steps.link.otherWay" }),
    );
    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith("/staff/home"));
    expect(redeem).not.toHaveBeenCalled();
  });

  it("still redirects a signed-in person who has no link", async () => {
    window.history.replaceState({}, "", "/staff/login");
    render(<StaffLoginClient />);
    await waitFor(() => expect(mockReplace).toHaveBeenCalledWith("/staff/home"));
  });

  it("navigates in the app when nobody was signed in", async () => {
    mockAuth = { ...mockAuth, isStaffUser: false };
    redeem.mockResolvedValue({ staff: { id: 7, name: "Dana" } });
    render(<StaffLoginClient />);
    fireEvent.click(linkButton());
    await waitFor(() => expect(mockPush).toHaveBeenCalledWith("/staff/home"));
    expect(mockRefreshStaffData).toHaveBeenCalled();
    expect(mockOpenAsNewSession).not.toHaveBeenCalled();
    expect(mockRelease).not.toHaveBeenCalled();
  });
});
