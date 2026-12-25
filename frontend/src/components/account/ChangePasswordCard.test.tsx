/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { authAPI } from "@/api/auth";
import { ChangePasswordCard } from "./ChangePasswordCard";

jest.mock("@/api/auth", () => ({
  authAPI: { getAuthMethods: jest.fn(), changePassword: jest.fn() },
}));

const methods = authAPI.getAuthMethods as jest.Mock;
const change = authAPI.changePassword as jest.Mock;
const t = (key: string) => key;

const refused = (status: number, data: unknown) => ({
  isAxiosError: true,
  response: { status, data },
});

async function fill(current: string, next: string) {
  render(<ChangePasswordCard email="owner@x.test" t={t} />);
  fireEvent.change(await screen.findByLabelText(/^password\.current/), {
    target: { value: current },
  });
  fireEvent.change(screen.getByLabelText(/^password\.new/), {
    target: { value: next },
  });
  fireEvent.click(screen.getByRole("button", { name: "password.submit" }));
}

beforeEach(() => {
  jest.clearAllMocks();
  methods.mockResolvedValue({
    methods: [{ provider: "email", has_password: true }],
  });
});

describe("ChangePasswordCard", () => {
  it("shows nothing for an account without a password", async () => {
    methods.mockResolvedValue({ methods: [{ provider: "google" }] });
    const { container } = render(<ChangePasswordCard email="" t={t} />);
    await waitFor(() => expect(methods).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });

  it("changes the password, empties the fields and says other devices are out", async () => {
    change.mockResolvedValue(undefined);
    await fill("old-password", "new-password");
    expect(await screen.findByText("password.success")).toHaveAttribute(
      "role",
      "status",
    );
    expect(change).toHaveBeenCalledWith("old-password", "new-password");
    expect(screen.getByLabelText(/^password\.current/)).toHaveValue("");
  });

  it("checks a short password before asking the server", async () => {
    await fill("old-password", "short");
    expect(screen.getByText("password.weak")).toBeInTheDocument();
    expect(screen.getByLabelText(/^password\.new/)).toHaveFocus();
    expect(change).not.toHaveBeenCalled();
  });

  it("tells a platform admin about the stricter rule", async () => {
    change.mockRejectedValue(
      refused(400, {
        code: "VALIDATION_WEAK_PASSWORD",
        params: { reason: "admin_password", min_length: 12 },
      }),
    );
    await fill("old-password", "new-password");
    expect(await screen.findByText("password.weakAdmin")).toBeInTheDocument();
    expect(screen.getByLabelText(/^password\.new/)).toHaveFocus();
  });

  it("puts a wrong current password on its field and keeps what was typed", async () => {
    change.mockRejectedValue(
      refused(400, {
        code: "AUTH_INVALID_CREDENTIALS",
        params: { reason: "current_password_wrong" },
      }),
    );
    await fill("not-it", "new-password");
    expect(await screen.findByText("password.currentWrong")).toBeInTheDocument();
    expect(screen.getByLabelText(/^password\.current/)).toHaveFocus();
    expect(screen.getByLabelText(/^password\.new/)).toHaveValue("new-password");
  });

  it.each([
    ["password.tooMany", refused(429, { code: "RATE_LIMITED" })],
    ["password.signOutPartial", refused(500, { code: "sign_out_partial" })],
    ["password.failed", refused(500, { code: "INTERNAL" })],
    // The answer got lost, so nobody may claim that nothing changed.
    ["password.unknown", new Error("Network Error")],
  ])("says %s when the change does not go through", async (text, error) => {
    change.mockRejectedValue(error);
    await fill("old-password", "new-password");
    expect(await screen.findByRole("alert")).toHaveTextContent(text);
  });
});
