/** @jest-environment jsdom */
/** On phones the banner covered the wizard's Start Conversation button. */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import { CookieConsent } from "@/components/CookieConsent";
import { CookieConsentProvider } from "@/contexts/CookieConsentContext";
import { AIMenuOnboardingModal } from "../AIMenuOnboardingModal";

jest.mock("next/navigation", () => ({
  usePathname: () => "/business/1/dashboard",
}));
jest.mock("@/i18n/OperatorLocaleProvider", () => ({
  ...jest.requireActual("@/i18n/OperatorLocaleProvider"),
  useSimpleLocale: () => ({ locale: "en", setLocale: () => {} }),
}));
jest.mock("../../AIMenuOnboarding", () => ({
  __esModule: true,
  default: () => <button type="button">Start Conversation</button>,
}));

const tree = (isOpen: boolean) => (
  <CookieConsentProvider>
    <AIMenuOnboardingModal
      tString={(key) => key}
      isOpen={isOpen}
      onClose={() => {}}
      businessId={1}
      currency="USD"
      onImportComplete={() => {}}
      initialTab="wizard"
    />
    <CookieConsent />
  </CookieConsentProvider>
);

const banner = () => document.querySelector("[data-cookie-consent]");

it("steps the unanswered banner aside while the import dialog is open", async () => {
  localStorage.clear();
  const { rerender } = render(tree(false));
  await waitFor(() => expect(banner()).not.toBeNull());

  rerender(tree(true));
  await screen.findByText("Start Conversation");
  expect(banner()).toBeNull();

  rerender(tree(false));
  await waitFor(() => expect(banner()).not.toBeNull());
});
