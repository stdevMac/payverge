/** @jest-environment jsdom */
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(""),
}));
jest.mock("@/api/auth", () => ({
  authAPI: {
    verifyEmail: jest.fn(),
    resendVerification: jest.fn(),
    correctEmail: jest.fn(),
  },
}));
jest.mock("@/api/business", () => ({ getMyBusinesses: jest.fn() }));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ refreshSession: jest.fn().mockResolvedValue(undefined) }),
}));

import { authAPI } from "@/api/auth";
jest.mock("@/contexts/CookieConsentContext", () => ({
  useSuppressCookieBanner: jest.fn(),
}));

import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";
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
    expect(screen.getByRole("button", { name: /Wrong address/ })).toBeVisible();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(document.body.textContent).not.toMatch(/fail|error|didn't work/i);
    expect(authAPI.verifyEmail).not.toHaveBeenCalled();
  });

  it("keeps the cookie banner off the instructions", async () => {
    renderPage();
    await screen.findByRole("heading", { name: "Check your inbox" });
    expect(useSuppressCookieBanner).toHaveBeenLastCalledWith(true);
  });

  it("still helps when the address is not known", async () => {
    renderPage();
    expect(
      await screen.findByText(/We sent you a link to confirm your email/),
    ).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /Email address/ })).toHaveValue("");
  });

  describe("with a mistyped address", () => {
    const correct = authAPI.correctEmail as jest.Mock;
    const openForm = async () => {
      rememberVerificationEmail("ana@exmaple.com");
      renderPage();
      fireEvent.click(await screen.findByRole("button", { name: /Wrong address/ }));
      return screen.getByRole("textbox", { name: /Correct email/ });
    };
    const password = () => document.querySelector('input[type="password"]')!;
    const send = () =>
      fireEvent.click(screen.getByRole("button", { name: "Send the link here" }));
    beforeEach(() => correct.mockReset());

    it("sends the link to the corrected address without a new sign-up", async () => {
      correct.mockResolvedValue(undefined);
      const field = await openForm();
      expect(field).toHaveValue("ana@exmaple.com");
      fireEvent.change(field, { target: { value: "ana@example.com" } });
      fireEvent.change(password(), { target: { value: "pass-word-1" } });
      send();

      expect(
        await screen.findByText(/We sent a link to ana@example\.com/),
      ).toBeInTheDocument();
      expect(correct).toHaveBeenCalledWith(
        "ana@exmaple.com",
        "pass-word-1",
        "ana@example.com",
      );
      expect(screen.getByText(/send it again in 60 s/)).toBeInTheDocument();
    });

    it("keeps the account's address, so a second correction still finds it", async () => {
      correct.mockResolvedValue(undefined);
      const field = await openForm();
      fireEvent.change(field, { target: { value: "ana@example.com" } });
      fireEvent.change(password(), { target: { value: "pass-word-1" } });
      send();
      await screen.findByText(/We sent a link to ana@example\.com/);
      fireEvent.click(screen.getByRole("button", { name: /Wrong address/ }));
      fireEvent.change(password(), { target: { value: "pass-word-1" } });
      send();
      await waitFor(() => expect(correct).toHaveBeenCalledTimes(2));
      expect(correct.mock.calls[1][0]).toBe("ana@exmaple.com");
    });

    it("asks for a valid address and the password before sending", async () => {
      const field = await openForm();
      fireEvent.change(field, { target: { value: "ana@" } });
      send();
      expect(screen.getByText(/Enter a valid email/)).toBeInTheDocument();
      expect(screen.getByText("Enter your password.")).toBeInTheDocument();
      expect(correct).not.toHaveBeenCalled();
    });

    it.each([
      [401, /doesn't match your account/],
      [409, /already confirmed/],
      [429, /Too many tries/],
      [500, /couldn't send the link/],
    ])("explains a %s answer", async (status, text) => {
      correct.mockRejectedValue(
        Object.assign(new Error("x"), { status, response: { status, data: {} } }),
      );
      await openForm();
      fireEvent.change(password(), { target: { value: "pass-word-1" } });
      send();
      expect(await screen.findByText(text)).toBeInTheDocument();
    });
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
