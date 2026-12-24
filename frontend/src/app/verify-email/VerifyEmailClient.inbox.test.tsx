/** @jest-environment jsdom */
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(""),
}));
jest.mock("@/api/auth", () => ({
  authAPI: { verifyEmail: jest.fn(), resendVerification: jest.fn() },
}));
jest.mock("@/api/business", () => ({ getMyBusinesses: jest.fn() }));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ refreshSession: jest.fn().mockResolvedValue(undefined) }),
}));

import { authAPI } from "@/api/auth";
import { rememberVerificationEmail } from "@/lib/verificationEmail";
import { SimpleTranslationProvider } from "@/i18n/SimpleTranslationProvider";
import VerifyEmailClient from "./VerifyEmailClient";

const renderPage = () =>
  render(
    <SimpleTranslationProvider>
      <VerifyEmailClient />
    </SimpleTranslationProvider>,
  );

describe("VerifyEmailClient without a token", () => {
  beforeEach(() => window.sessionStorage.clear());

  it("sends a new account to its inbox instead of reporting a failure", async () => {
    rememberVerificationEmail("ana@example.com");
    renderPage();

    expect(
      await screen.findByRole("heading", { name: "Check your inbox" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/We sent a link to ana@example\.com/)).toBeInTheDocument();
    // The address is known, so nobody has to type it again.
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.getByRole("link", { name: /Start again/ })).toHaveAttribute(
      "href",
      "/dashboard?auth=signup",
    );
    expect(screen.queryByRole("alert")).toBeNull();
    expect(document.body.textContent).not.toMatch(/fail|error|didn't work/i);
    expect(authAPI.verifyEmail).not.toHaveBeenCalled();
  });

  it("still helps when the address is not known", async () => {
    renderPage();
    expect(
      await screen.findByText(/We sent you a link to confirm your email/),
    ).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /Email address/ })).toHaveValue("");
  });

  it("counts down before the link can be sent again, and again after that", async () => {
    jest.useFakeTimers();
    try {
      (authAPI.resendVerification as jest.Mock).mockResolvedValue({});
      rememberVerificationEmail("ana@example.com");
      renderPage();

      expect(screen.getByText(/send it again in 60 s/)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Send it again" })).toBeNull();
      act(() => jest.advanceTimersByTime(20_000));
      expect(screen.getByText(/send it again in 40 s/)).toBeInTheDocument();
      act(() => jest.advanceTimersByTime(40_000));

      fireEvent.click(screen.getByRole("button", { name: "Send it again" }));
      await waitFor(() =>
        expect(screen.getByRole("status")).toHaveTextContent(/fresh link/),
      );
      expect(authAPI.resendVerification).toHaveBeenCalledWith("ana@example.com");
      expect(screen.getByText(/send it again in 60 s/)).toBeInTheDocument();
    } finally {
      jest.useRealTimers();
    }
  });
});
