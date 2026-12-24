/** @jest-environment jsdom */
import fs from "node:fs";
import path from "node:path";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { PublicBusiness } from "@/api/publicBusiness";
import BusinessFooter from "@/components/business-page/BusinessFooter";
import {
  CookieConsentProvider,
  useCookieConsent,
} from "@/contexts/CookieConsentContext";
import { readConsent, writeConsent } from "@/lib/analytics/consentGate";

function Decision() {
  const { consent } = useCookieConsent();
  return <output>{consent ? "decided" : "undecided"}</output>;
}

const footer = (business: object, previewMode?: boolean) => (
  <CookieConsentProvider>
    <Decision />
    <BusinessFooter
      business={business as PublicBusiness}
      operatingHours={[]}
      designSettings={{ primary_color: "#1a6b6a", secondary_color: "#1a6b6a" }}
      previewMode={previewMode}
      t={(key) => key}
    />
  </CookieConsentProvider>
);

describe("cookie preferences on guest pages", () => {
  beforeEach(() => {
    window.localStorage.clear();
    writeConsent({ analytics: true, marketing: true });
  });

  it.each([
    ["full", { id: 1, name: "Bistro", phone: "123" }],
    ["slim", { id: 1, name: "Bistro" }],
  ])("the %s venue footer reopens the cookie choice", async (_name, business) => {
    render(footer(business));
    expect(screen.getByRole("status")).toHaveTextContent(/^decided/);
    await userEvent.click(
      screen.getByRole("button", { name: "cookies.footer.preferences" }),
    );
    expect(screen.getByRole("status")).toHaveTextContent("undecided");
    expect(readConsent()).toBeNull();
  });

  it("does nothing in the dashboard preview", async () => {
    render(footer({ id: 1, name: "Bistro" }, true));
    await userEvent.click(
      screen.getByRole("button", { name: "cookies.footer.preferences" }),
    );
    expect(readConsent()).not.toBeNull();
  });

  it("is on the table page", () => {
    const source = fs.readFileSync(path.join(__dirname, "GuestTableView.tsx"), "utf8");
    expect(source).toMatch(/landing-footer-rail[\s\S]*<CookiePreferencesButton t=\{t\} \/>/);
  });
});
