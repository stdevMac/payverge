/** @jest-environment jsdom */
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams("token=invalid-qa"),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es" }),
  getTranslation: (key: string) => {
    const map: Record<string, string> = {
      "verifyEmail.messages.failed": "No se pudo verificar el correo.",
      "verifyEmail.resend.emailLabel": "Correo electrónico",
      "verifyEmail.resend.emailPlaceholder": "tu@ejemplo.com",
      "verifyEmail.resend.submit": "Reenviar correo de verificación",
      "verifyEmail.resend.prompt": "¿No recibiste el correo?",
      "verifyEmail.headings.error": "No se pudo verificar",
      "verifyEmail.labels.error": "Error",
    };
    return map[key] ?? key;
  },
}));

jest.mock("@/api/auth", () => ({
  authAPI: {
    verifyEmail: jest.fn(),
    resendVerification: jest.fn(),
  },
}));

jest.mock("@/api/business", () => ({ getMyBusinesses: jest.fn() }));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ refreshSession: jest.fn().mockResolvedValue(undefined) }),
}));

import { authAPI } from "@/api/auth";
import VerifyEmailClient from "./VerifyEmailClient";

describe("VerifyEmailClient invalid token (#457)", () => {
  it("shows localized failure copy and names the email field by purpose", async () => {
    (authAPI.verifyEmail as jest.Mock).mockRejectedValue({
      status: 400,
      message: "Please check the form and try again.",
      response: {
        status: 400,
        data: {
          error: "Please check the form and try again.",
          code: "invalid_token",
        },
      },
    });

    render(<VerifyEmailClient />);

    expect(
      await screen.findByText("No se pudo verificar el correo."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Please check the form and try again."),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("textbox", { name: /correo electrónico/i }),
    ).toBeInTheDocument();
  });

  it("does not call the link expired when the server could not be reached", async () => {
    (authAPI.verifyEmail as jest.Mock)
      .mockRejectedValueOnce(Object.assign(new Error("Network"), { code: "ERR_NETWORK" }))
      .mockResolvedValue({ message: "ok" });
    render(<VerifyEmailClient />);
    const again = await screen.findByRole("button", {
      name: "verifyEmail.actions.tryAgain",
    });
    expect(screen.queryByText("No se pudo verificar el correo.")).toBeNull();
    fireEvent.click(again);
    expect(
      await screen.findByText("verifyEmail.headings.success"),
    ).toBeInTheDocument();
  });

  it.each([
    [429, "verifyEmail.messages.tooManyTries"],
    [408, "verifyEmail.messages.unreachable"],
  ])("does not call the link bad after a %s", async (status, message) => {
    (authAPI.verifyEmail as jest.Mock)
      .mockRejectedValueOnce({ status, response: { status, data: {} } })
      .mockResolvedValue({ message: "ok" });
    render(<VerifyEmailClient />);
    // Announced to screen readers when it replaces "Verifying".
    expect(await screen.findByText(message)).toHaveAttribute(
      "aria-live",
      "polite",
    );
    fireEvent.click(
      screen.getByRole("button", { name: "verifyEmail.actions.tryAgain" }),
    );
    expect(
      await screen.findByText("verifyEmail.headings.success"),
    ).toBeInTheDocument();
  });

  it("keeps the resend form and says so when the request failed", async () => {
    (authAPI.verifyEmail as jest.Mock).mockRejectedValue(new Error("bad"));
    (authAPI.resendVerification as jest.Mock)
      .mockRejectedValueOnce({ response: { status: 429 } })
      .mockResolvedValue({});
    render(<VerifyEmailClient />);
    const submit = await screen.findByRole("button", {
      name: "Reenviar correo de verificación",
    });
    const form = submit.closest("form")!;

    fireEvent.submit(form);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "verifyEmail.resend.error",
    );
    expect(screen.queryByText("verifyEmail.resend.sent")).toBeNull();

    fireEvent.submit(form);
    expect(
      await screen.findByText("verifyEmail.resend.sent"),
    ).toBeInTheDocument();
  });
});
