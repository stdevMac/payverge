/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import "@testing-library/jest-dom";
import InviteLinkFallbackModal from "../InviteLinkFallbackModal";

jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
import { toast } from "react-hot-toast";
import { getTranslation } from "@/i18n/getTranslation";

const URL_UNDER_TEST =
  "https://pos.example/staff/accept-invitation?token=abc123";
const writeText = jest.fn();
const english = (key: string) =>
  getTranslation(
    `businessDashboard.dashboard.staffManagement.${key}`,
    "en",
  ) as string;

const renderModal = (
  props: Partial<React.ComponentProps<typeof InviteLinkFallbackModal>> = {},
) =>
  render(
    <InviteLinkFallbackModal
      isOpen
      name="Ana"
      email="new.hire@example.com"
      invitationUrl={URL_UNDER_TEST}
      onClose={jest.fn()}
      tString={(key) => key}
      {...props}
    />,
  );

const setShare = (share?: jest.Mock) =>
  Object.defineProperty(navigator, "share", {
    configurable: true,
    value: share,
  });

describe("InviteLinkFallbackModal (P2-21)", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    writeText.mockReset().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    setShare(undefined);
  });

  it("shows the invitation link read-only and copies it", async () => {
    renderModal();
    const input = screen.getByLabelText("inviteFallback.linkLabel");
    expect(input).toHaveValue(URL_UNDER_TEST);
    expect(input).toHaveAttribute("readonly");
    expect(
      screen.queryByRole("button", { name: "inviteFallback.share" }),
    ).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "inviteFallback.copy" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(URL_UNDER_TEST));
    expect(toast.success).toHaveBeenCalledWith("inviteFallback.copied");
  });

  it("shares the link where the device can", async () => {
    const share = jest.fn().mockResolvedValue(undefined);
    setShare(share);
    renderModal();
    fireEvent.click(screen.getByRole("button", { name: "inviteFallback.share" }));
    await waitFor(() =>
      expect(share).toHaveBeenCalledWith({ url: URL_UNDER_TEST }),
    );
    expect(writeText).not.toHaveBeenCalled();
  });

  it.each([
    ["AbortError", 0],
    ["NotAllowedError", 1],
  ])("after %s copies the link %p times", async (name, copies) => {
    const share = jest
      .fn()
      .mockRejectedValue(Object.assign(new Error("x"), { name }));
    setShare(share);
    renderModal();
    fireEvent.click(screen.getByRole("button", { name: "inviteFallback.share" }));
    await waitFor(() => expect(share).toHaveBeenCalled());
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(copies));
  });

  it("names the person and mentions no failed email when email is off", () => {
    renderModal({ emailOff: true, tString: english });
    expect(screen.getByText("Share this link with Ana")).toBeInTheDocument();
    expect(screen.queryByText(/couldn't email/i)).toBeNull();
    expect(screen.queryByText(/\{(name|email)\}/)).toBeNull();
  });

  it("says so when an email could not be sent", () => {
    renderModal({ tString: english });
    expect(
      screen.getByText(/couldn't email new\.hire@example\.com/i),
    ).toBeInTheDocument();
  });

  it("renders nothing when closed", () => {
    renderModal({ isOpen: false });
    expect(screen.queryByLabelText("inviteFallback.linkLabel")).toBeNull();
  });
});
