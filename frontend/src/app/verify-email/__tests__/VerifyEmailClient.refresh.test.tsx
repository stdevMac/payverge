/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";

let mockSearchParamsValue = new URLSearchParams("token=tok_valid");
jest.mock("next/navigation", () => ({
  useRouter: () => ({ replace: jest.fn(), back: jest.fn(), push: jest.fn() }),
  useSearchParams: () => mockSearchParamsValue,
}));

const mockVerifyEmail = jest.fn();
const mockResendVerification = jest.fn();
jest.mock("@/api/auth", () => ({
  authAPI: {
    verifyEmail: (...args: unknown[]) => mockVerifyEmail(...args),
    resendVerification: (...args: unknown[]) => mockResendVerification(...args),
  },
}));

const mockRefreshSession = jest.fn().mockResolvedValue(undefined);
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ refreshSession: mockRefreshSession }),
}));

const mockGetMyBusinesses = jest.fn();
jest.mock("@/api/business", () => ({
  getMyBusinesses: () => mockGetMyBusinesses(),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

import VerifyEmailClient from "../VerifyEmailClient";

describe("VerifyEmailClient — provider refresh on verify success", () => {
  beforeEach(() => {
    mockVerifyEmail.mockReset();
    mockRefreshSession.mockClear();
  });

  it("calls refreshSession() after a successful verification so the emailVerified banner clears in-tab", async () => {
    mockVerifyEmail.mockResolvedValue({ message: "Email verified successfully" });
    render(<VerifyEmailClient />);

    await waitFor(() =>
      expect(
        screen.getByText("verifyEmail.messages.successDefault"),
      ).toBeInTheDocument(),
    );
    expect(mockRefreshSession).toHaveBeenCalledTimes(1);
  });

  it("does NOT refresh on verification failure", async () => {
    mockVerifyEmail.mockRejectedValue(new Error("Invalid or expired verification token"));
    render(<VerifyEmailClient />);

    await waitFor(() =>
      expect(screen.getByText("verifyEmail.headings.error")).toBeInTheDocument(),
    );
    expect(mockRefreshSession).not.toHaveBeenCalled();
  });

  it.each([
    ["no venue", [], "verifyEmail.actions.setUpRestaurant", "/business/register"],
    [
      "only the demo venue",
      [{ id: 1, is_demo: true }],
      "verifyEmail.actions.setUpRestaurant",
      "/business/register",
    ],
    [
      "a venue",
      [{ id: 2 }],
      "verifyEmail.actions.continueToDashboard",
      "/dashboard",
    ],
  ])("sends a signed-in account with %s to its next step", async (_, venues, name, href) => {
    mockVerifyEmail.mockResolvedValue({ message: "ok" });
    mockRefreshSession.mockResolvedValueOnce(true);
    mockGetMyBusinesses.mockResolvedValue(venues);
    render(<VerifyEmailClient />);
    expect(await screen.findByRole("link", { name })).toHaveAttribute("href", href);
  });
});
