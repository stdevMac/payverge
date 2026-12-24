/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import GuestResetPasswordClient from "./GuestResetPasswordClient";

let mockSearch = "token=abc";
const mockReset = jest.fn();

jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
}));
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({ t: (key: string) => key }),
}));
jest.mock("@/api/crm", () => ({
  crmAPI: { resetPassword: (...args: unknown[]) => mockReset(...args) },
}));

function submit(password: string) {
  fireEvent.change(screen.getByLabelText("customerAuth.reset.newPassword"), {
    target: { value: password },
  });
  fireEvent.click(
    screen.getByRole("button", { name: "customerAuth.reset.button" }),
  );
}

describe("GuestResetPasswordClient", () => {
  beforeEach(() => {
    mockSearch = "token=abc";
    mockReset.mockReset();
  });

  it("says the link is unusable when there is no token", () => {
    mockSearch = "";
    render(<GuestResetPasswordClient />);
    expect(
      screen.getByText("customerAuth.reset.invalidTitle"),
    ).toBeInTheDocument();
  });

  it("refuses a password that is too short or over 72 bytes", async () => {
    render(<GuestResetPasswordClient />);
    submit("short");
    submit("é".repeat(37));
    expect(
      await screen.findByText("customerAuth.validation.passwordTooLong"),
    ).toBeInTheDocument();
    expect(mockReset).not.toHaveBeenCalled();
  });

  it("sends the token and confirms the change", async () => {
    mockReset.mockResolvedValue({});
    render(<GuestResetPasswordClient />);
    submit("a-new-password");
    expect(
      await screen.findByText("customerAuth.reset.doneTitle"),
    ).toBeInTheDocument();
    expect(mockReset).toHaveBeenCalledWith("abc", "a-new-password");
  });

  it.each([
    [{ status: 400 }, "customerAuth.reset.invalidTitle"],
    [
      {
        status: 500,
        response: { status: 500, data: { code: "sign_out_partial" } },
      },
      "customerAuth.reset.signOutPartial",
    ],
    [{ status: 500 }, "customerAuth.login.errorOccurred"],
  ])("explains failure %j", async (shape, expected) => {
    mockReset.mockRejectedValue(Object.assign(new Error("x"), shape));
    render(<GuestResetPasswordClient />);
    submit("a-new-password");
    await waitFor(() => expect(screen.getByText(expected)).toBeInTheDocument());
  });
});
