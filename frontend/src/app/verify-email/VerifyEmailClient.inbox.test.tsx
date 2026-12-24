/** @jest-environment jsdom */
import { render, screen } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(""),
}));
jest.mock("@/api/auth", () => ({
  authAPI: { verifyEmail: jest.fn(), resendVerification: jest.fn() },
}));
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
    expect(screen.getByRole("textbox", { name: /Email address/ })).toHaveValue(
      "ana@example.com",
    );
    expect(screen.queryByText("Verification failed")).not.toBeInTheDocument();
    expect(authAPI.verifyEmail).not.toHaveBeenCalled();
  });

  it("still helps when the address is not known", async () => {
    renderPage();
    expect(
      await screen.findByText(/We sent you a link to confirm your email/),
    ).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /Email address/ })).toHaveValue("");
  });
});
