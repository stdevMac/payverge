/**
 * @jest-environment jsdom
 */
import {
  loadCookieConsentCopy,
  COOKIE_CONSENT_GUEST_KEYS,
} from "./cookieConsentCopy";

describe("cookieConsentCopy (NEW-3)", () => {
  it("returns Arabic banner copy for ar", async () => {
    const { copy, locale } = await loadCookieConsentCopy("ar");
    expect(locale).toBe("ar");
    expect(copy.title).toBe("نحن نقدر خصوصيتك");
    expect(copy.acceptAll).toBe("قبول الكل");
    expect(copy.declineAll).toBeTruthy();
  });

  it("takes the locale header as the proxy writes it, and English for the rest", async () => {
    expect((await loadCookieConsentCopy("es-ar")).locale).toBe("es-AR");
    expect((await loadCookieConsentCopy("es")).copy.title).toBe(
      "Tu privacidad nos importa",
    );
    expect((await loadCookieConsentCopy("xx")).locale).toBe("en");
  });

  it("lists all required guest cookie keys", () => {
    expect(COOKIE_CONSENT_GUEST_KEYS.length).toBeGreaterThanOrEqual(15);
    expect(COOKIE_CONSENT_GUEST_KEYS).toContain("cookies.banner.title");
    expect(COOKIE_CONSENT_GUEST_KEYS).toContain("cookies.footer.preferences");
  });
});
