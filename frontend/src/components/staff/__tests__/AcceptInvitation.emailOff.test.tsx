/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import "@testing-library/jest-dom";

const mockPush = jest.fn();
const mockLogout = jest.fn().mockResolvedValue(undefined);
const mockClearStaffSession = jest.fn().mockResolvedValue(undefined);
const mockAuth = {
  refreshStaffData: jest.fn(),
  isInitialized: true,
  isStaffUser: false,
  isOAuthUser: false,
  isWeb3User: false,
  oauthData: null,
  staffData: null,
  walletAddress: null,
};

jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: mockPush, replace: jest.fn() }),
  useSearchParams: () => new URLSearchParams("token=tok-123"),
}));
jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: jest.requireActual("@/i18n/getTranslation").getTranslation,
}));
// Stable identity required: AcceptInvitation's load effect depends on
// localizeError. A new function per render would re-fire setStep("loading")
// forever (real useApiErrorMessage returns useCallback).
jest.mock("@/i18n/useApiErrorMessage", () => {
  const localizeError = (error: unknown) =>
    error instanceof Error ? error.message : "error";
  return {
    useApiErrorMessage: () => localizeError,
  };
});
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => mockAuth,
}));
jest.mock("@/utils/staffAuth", () => ({
  setStaffData: jest.fn(),
  openAsNewSession: jest.fn(),
  clearStaffSession: (...args: unknown[]) => mockClearStaffSession(...args),
}));
jest.mock("@/api/auth", () => ({
  logout: (...args: unknown[]) => mockLogout(...args),
}));
jest.mock("../../../api/staff", () => ({
  getInvitationPreview: jest.fn().mockResolvedValue({
    email: "hire@resto.test",
    name: "",
    role: "server",
    business_id: 1,
    business_name: "Resto",
    business_custom_url: "resto",
    business_slug: "resto-a1b2",
    expires_at: new Date(Date.now() + 86400000).toISOString(),
  }),
  acceptInvitation: jest.fn(),
}));

import AcceptInvitation from "../AcceptInvitation";

import { toast } from "react-hot-toast";
import * as StaffAPI from "../../../api/staff";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";

const setEmail = (email: boolean) =>
  setInstanceForTests(
    parseInstanceInfo({ registration_mode: "invite", features: { email } }),
  );

describe("AcceptInvitation next steps follow the email setting", () => {
  afterEach(() => resetInstanceCacheForTests());

  it("promises no code when email is off", async () => {
    setEmail(false);
    render(<AcceptInvitation token="tok-123" />);
    expect(
      await screen.findByText(/ask the owner or your manager for a sign-in link/),
    ).toBeInTheDocument();
    expect(document.body).not.toHaveTextContent(/code/i);
  });

  it("mentions the code when email is on", async () => {
    setEmail(true);
    render(<AcceptInvitation token="tok-123" />);
    expect(await screen.findByText(/code we send you/)).toBeInTheDocument();
  });

  it("marks and focuses the empty name instead of a dead button", async () => {
    setEmail(false);
    (StaffAPI.acceptInvitation as jest.Mock).mockResolvedValue({ staff: {} });
    render(<AcceptInvitation token="tok-123" />);
    const join = await screen.findByRole("button", { name: "Join the team" });
    expect(join).toBeEnabled();
    fireEvent.click(join);
    const name = screen.getByRole("textbox");
    expect(name).toHaveFocus();
    expect(screen.getByText("Enter your name")).toBeInTheDocument();
    expect(StaffAPI.acceptInvitation).not.toHaveBeenCalled();

    fireEvent.change(name, { target: { value: "Ana" } });
    fireEvent.submit(name.closest("form") as HTMLFormElement);
    await waitFor(() =>
      expect(StaffAPI.acceptInvitation).toHaveBeenCalledWith({
        token: "tok-123",
        name: "Ana",
      }),
    );
    // Straight to the work screen with a short welcome, no page in between.
    await waitFor(() => expect(mockPush).toHaveBeenCalledTimes(1));
    expect(mockPush.mock.calls[0][0]).toBe("/staff/home");
    expect(toast.success).toHaveBeenCalledWith("Welcome to Resto!");
  });
});
