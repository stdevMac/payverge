import { welcomeSubtitleKey } from "./welcomeSubtitleKey";

import en from "@/i18n/messages/en/businessDashboard.json";
import es from "@/i18n/messages/es/businessDashboard.json";
import esAR from "@/i18n/messages/es-ar/businessDashboard.json";

// Issue #795: "Your business is ready to accept payments" must be backed by
// backend plugin flags, never hardcoded.
describe("welcomeSubtitleKey", () => {
  const owner = { isStaffUser: false };

  it("claims payment-readiness only with a verified enabled rail", () => {
    expect(
      welcomeSubtitleKey({
        ...owner,
        paymentRailsKnown: true,
        anyPaymentRailEnabled: true,
      }),
    ).toBe("welcome.subtitle");
  });

  it("names cash, and cards only where they can be connected (#795)", () => {
    const railsOff = {
      ...owner,
      paymentRailsKnown: true,
      anyPaymentRailEnabled: false,
    };
    expect(welcomeSubtitleKey({ ...railsOff, cardsOffered: true })).toBe(
      "welcome.subtitleNoPaymentRail",
    );
    expect(welcomeSubtitleKey(railsOff)).toBe("welcome.subtitleCashOnly");
  });

  it("says nothing about payments while the setup guide is on screen", () => {
    expect(
      welcomeSubtitleKey({
        ...owner,
        guideVisible: true,
        paymentRailsKnown: true,
        anyPaymentRailEnabled: true,
      }),
    ).toBeNull();
  });

  it("says nothing while plugin flags have not loaded", () => {
    expect(
      welcomeSubtitleKey({
        ...owner,
        paymentRailsKnown: false,
        anyPaymentRailEnabled: false,
      }),
    ).toBeNull();
    // Stale "enabled" without loaded flags is not evidence either.
    expect(
      welcomeSubtitleKey({
        ...owner,
        paymentRailsKnown: false,
        anyPaymentRailEnabled: true,
      }),
    ).toBeNull();
  });

  it("keeps role-specific staff subtitles untouched", () => {
    for (const role of ["kitchen", "host", "server", "manager"]) {
      expect(
        welcomeSubtitleKey({
          isStaffUser: true,
          staffRole: role,
          paymentRailsKnown: false,
          anyPaymentRailEnabled: false,
        }),
      ).toBe(`roleSpecific.${role}.welcome.subtitle`);
    }
  });

  it("has the cash subtitles in every operator locale", () => {
    for (const [name, bundle] of Object.entries({ en, es, "es-ar": esAR })) {
      const welcome = (
        bundle as { overview?: { welcome?: Record<string, string> } }
      ).overview?.welcome;
      for (const key of ["subtitleNoPaymentRail", "subtitleCashOnly"]) {
        expect(welcome?.[key]).toBeTruthy();
        // Neither may claim online readiness, nor read as "cannot take payments".
        expect(welcome?.[key] ?? "").not.toMatch(
          /ready to accept payments|listo para aceptar pagos|start accepting|empezar a aceptar/i,
        );
      }
      expect(name).toBeTruthy();
    }
  });
});
