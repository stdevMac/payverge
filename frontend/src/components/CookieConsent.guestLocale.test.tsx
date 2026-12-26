/** @jest-environment jsdom */
import React from "react";
import { act, render, screen } from "@testing-library/react";

let mockPath = "/";
jest.mock("next/navigation", () => ({ usePathname: () => mockPath }));
// What the dashboard used on this device stays Spanish.
jest.mock("@/i18n/OperatorLocaleProvider", () => ({
  useSimpleLocale: () => ({ locale: "es", setLocale: () => {} }),
}));

import { CookieConsentProvider } from "@/contexts/CookieConsentContext";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import { CookieConsent } from "@/components/CookieConsent";

const FRENCH = "Refuser les non essentiels";
const show = (path: string, requestLocale: string) => {
  mockPath = path;
  localStorage.clear();
  return render(
    <CookieConsentProvider>
      <CookieConsent requestLocale={requestLocale} />
    </CookieConsentProvider>,
  );
};

it.each([
  "/",
  "/es",
  "/b/bistro",
  "/es/b/bistro",
  "/t/T1/menu",
  "/delivery/abc",
  "/reservations/abc",
])("speaks the language the server built %s in", async (path) => {
  show(path, "fr");
  expect(await screen.findByText(FRENCH)).toBeInTheDocument();
});

it("follows a language switch on the page", async () => {
  show("/b/bistro", "es");
  expect(await screen.findByText("Rechazar las no esenciales")).toBeInTheDocument();
  act(() => {
    window.dispatchEvent(
      new CustomEvent("guestLanguageChange", { detail: { language: "fr" } }),
    );
  });
  expect(await screen.findByText(FRENCH)).toBeInTheDocument();
});

it("keeps the operator's language on the dashboard", async () => {
  show("/business/1/dashboard", "fr");
  expect(await screen.findByText("Rechazar las no esenciales")).toBeInTheDocument();
});

it("names the site by the instance's own name", async () => {
  setInstanceForTests(
    parseInstanceInfo({
      product_name: "Bistro OS",
      registration_mode: "invite",
      features: {},
    }),
  );
  show("/privacy-policy", "en");
  await screen.findByText("Rechazar las no esenciales");
  expect(document.body).toHaveTextContent("Bistro OS");
  expect(document.body).not.toHaveTextContent("Payverge");
  resetInstanceCacheForTests();
});
