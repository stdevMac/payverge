/** @jest-environment jsdom */
import { act, fireEvent, render, screen } from "@testing-library/react";
import { authAPI } from "@/api/auth";
import ForgotPasswordClient from "../ForgotPasswordClient";

jest.mock("@/api/auth", () => ({
  authAPI: { requestPasswordReset: jest.fn() },
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const requestReset = authAPI.requestPasswordReset as jest.Mock;

const submit = () =>
  act(async () => {
    fireEvent.submit(
      screen.getByRole("textbox").closest("form") as HTMLFormElement,
    );
  });

describe("ForgotPasswordClient when the request fails", () => {
  it.each([
    ["offline", { isAxiosError: true }, "forgotPassword.request.sendFailed"],
    [
      "server restarting",
      { isAxiosError: true, response: { status: 503, data: {} } },
      "forgotPassword.request.sendFailed",
    ],
    [
      "rate limited",
      { isAxiosError: true, response: { status: 429, data: {} } },
      "forgotPassword.request.tooManyRequests",
    ],
  ])("keeps the form and says so: %s", async (_label, error, message) => {
    requestReset.mockReset();
    requestReset.mockRejectedValueOnce(error).mockResolvedValueOnce(undefined);
    render(<ForgotPasswordClient />);
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: "owner@example.com" },
    });
    await submit();
    expect(screen.getByRole("alert")).toHaveTextContent(message);
    expect(screen.getByRole("textbox")).toHaveValue("owner@example.com");

    await submit();
    expect(requestReset).toHaveBeenCalledTimes(2);
    expect(
      screen.getByText("forgotPassword.success.headline"),
    ).toBeInTheDocument();
  });
});
