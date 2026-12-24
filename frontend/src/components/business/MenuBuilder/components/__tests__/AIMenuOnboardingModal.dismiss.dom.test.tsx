/** @jest-environment jsdom */
/** A stray click or Esc threw away a menu that took minutes to import. */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { AIMenuOnboardingModal } from "../AIMenuOnboardingModal";

jest.mock("@/contexts/CookieConsentContext", () => ({
  useSuppressCookieBanner: jest.fn(),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("../../AIMenuOnboarding/PDFDigitizer", () => ({
  __esModule: true,
  default: ({
    onExtracted,
    onBusyChange,
  }: {
    onExtracted: (menu: unknown) => void;
    onBusyChange: (busy: boolean) => void;
  }) => (
    <>
      <button onClick={() => onBusyChange(true)}>start</button>
      <button
        onClick={() => {
          onBusyChange(false);
          onExtracted({ restaurant_name: "R", currency: "$", categories: [] });
        }}
      >
        extracted
      </button>
    </>
  ),
}));
jest.mock("../../AIMenuOnboarding/AIWizard", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("../../AIMenuOnboarding/MenuReviewEditor", () => ({
  __esModule: true,
  default: ({
    onSanitizationBlockingChange,
  }: {
    onSanitizationBlockingChange: (blocking: boolean) => void;
  }) => (
    <button
      onClick={() => {
        onSanitizationBlockingChange(true);
        onSanitizationBlockingChange(false);
      }}
    >
      sanitized
    </button>
  ),
}));

const onClose = jest.fn();
const setup = () => {
  render(
    <AIMenuOnboardingModal
      tString={(key) => key}
      isOpen
      onClose={onClose}
      businessId={1}
      currency="USD"
      onImportComplete={jest.fn()}
      initialTab="pdf"
    />,
  );
  return userEvent.setup();
};

beforeEach(() => jest.clearAllMocks());

it("closes on Esc while there is nothing to lose", async () => {
  const user = setup();
  await screen.findByText("start");
  await user.keyboard("{Escape}");
  expect(onClose).toHaveBeenCalledTimes(1);
});

it("stays open on Esc while a menu is read and while it is reviewed", async () => {
  const user = setup();
  await user.click(await screen.findByText("start"));
  await user.keyboard("{Escape}");
  await user.click(screen.getByText("extracted"));
  await user.keyboard("{Escape}");
  await user.click(await screen.findByText("sanitized"));
  await user.keyboard("{Escape}");
  expect(onClose).not.toHaveBeenCalled();
});

it("asks before the close button discards the menu", async () => {
  const user = setup();
  await user.click(await screen.findByText("extracted"));
  await screen.findByText("sanitized");
  await user.click(screen.getByRole("button", { name: "Close" }));
  expect(onClose).not.toHaveBeenCalled();
  await user.click(
    await screen.findByRole("button", { name: "aiOnboarding.discardKeep" }),
  );
  await waitFor(() =>
    expect(
      screen.queryByText("aiOnboarding.discardTitle"),
    ).not.toBeInTheDocument(),
  );
  await user.click(screen.getByRole("button", { name: "Close" }));
  await user.click(
    await screen.findByRole("button", { name: "aiOnboarding.discardConfirm" }),
  );
  expect(onClose).toHaveBeenCalledTimes(1);
});
