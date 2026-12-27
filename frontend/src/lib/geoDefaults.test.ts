import {
  COUNTRY_OPTIONS,
  BUSINESS_TYPE_OPTIONS,
  getDefaultsForCountry,
  defaultRegisterCountryForLocale,
  menuLanguageForCountry,
  unsupportedLocalCurrency,
} from "./geoDefaults";
import { guestLocales } from "@/i18n/localeRegistry";
import { ISO_3166_ALPHA2_CODES } from "./isoCountries";

describe("menuLanguageForCountry", () => {
  it.each([
    ["BR", "en", "pt"],
    ["br", "es", "pt"],
    ["AR", "es", "es-AR"],
    ["MX", "es-AR", "es"],
    ["US", "es-AR", "es"],
    ["CA", "en", "en"],
    ["CH", "en", "en"],
    ["CH", "es", "de"],
    ["BE", "en", "nl"],
    ["FI", "es", "es"],
    ["", "es-AR", "es-AR"],
  ])("%s with a dashboard in %s starts in %s", (country, locale, language) => {
    expect(menuLanguageForCountry(country, locale)).toBe(language);
  });

  it("only gives languages guests can pick", () => {
    for (const { code } of COUNTRY_OPTIONS) {
      expect(guestLocales).toContain(menuLanguageForCountry(code, "en"));
    }
  });
});

describe("getDefaultsForCountry", () => {
  it("derives Argentina", () => {
    expect(getDefaultsForCountry("AR")).toEqual({
      currency: "ARS",
      timezone: "America/Argentina/Buenos_Aires",
    });
  });
  it("derives US", () => {
    expect(getDefaultsForCountry("US")).toEqual({
      currency: "USD",
      timezone: "America/New_York",
    });
  });
  it("is case-insensitive and trims", () => {
    expect(getDefaultsForCountry("  mx ")).toEqual({
      currency: "MXN",
      timezone: "America/Mexico_City",
    });
  });
  it("preselects Argentina on es-AR register (#912)", () => {
    expect(defaultRegisterCountryForLocale("es-AR")).toBe("AR");
    expect(defaultRegisterCountryForLocale("es-ar")).toBe("AR");
    expect(getDefaultsForCountry(defaultRegisterCountryForLocale("es-AR"))).toEqual({
      currency: "ARS",
      timezone: "America/Argentina/Buenos_Aires",
    });
    expect(defaultRegisterCountryForLocale("en")).toBe("");
    expect(defaultRegisterCountryForLocale("es")).toBe("");
  });

  it("falls back to USD/UTC for unknown", () => {
    expect(getDefaultsForCountry("ZZ")).toEqual({ currency: "USD", timezone: "UTC" });
    expect(getDefaultsForCountry("")).toEqual({ currency: "USD", timezone: "UTC" });
  });
  it("derives the LatAm expansion countries", () => {
    expect(getDefaultsForCountry("CL")).toEqual({
      currency: "CLP",
      timezone: "America/Santiago",
    });
    expect(getDefaultsForCountry("CO")).toEqual({
      currency: "COP",
      timezone: "America/Bogota",
    });
    expect(getDefaultsForCountry("PE")).toEqual({
      currency: "PEN",
      timezone: "America/Lima",
    });
    expect(getDefaultsForCountry("EC")).toEqual({
      currency: "USD",
      timezone: "America/Guayaquil",
    });
  });
});

describe("countries without a supported currency", () => {
  it("prices Guatemala in USD, in its own time zone, and names the currency", () => {
    expect(getDefaultsForCountry("GT")).toEqual({
      currency: "USD",
      timezone: "America/Guatemala",
    });
    expect(unsupportedLocalCurrency("gt")).toBe("GTQ");
  });
  it("says nothing where the country's own currency is used", () => {
    for (const code of ["AR", "US", "EC", "PA", "FI", "ZZ", ""]) {
      expect(unsupportedLocalCurrency(code)).toBeNull();
    }
  });
  it("never leaves a country in UTC", () => {
    const utc = ISO_3166_ALPHA2_CODES.filter(
      (code) => getDefaultsForCountry(code).timezone === "UTC",
    );
    expect(utc).toEqual([]);
  });
  it("only names a missing currency where the price is in USD", () => {
    for (const code of ISO_3166_ALPHA2_CODES) {
      if (unsupportedLocalCurrency(code)) {
        expect(getDefaultsForCountry(code).currency).toBe("USD");
      }
    }
  });
});

describe("option lists", () => {
  it("country options cover the derivation table", () => {
    expect(COUNTRY_OPTIONS.find((c) => c.code === "AR")).toBeTruthy();
    expect(COUNTRY_OPTIONS.length).toBeGreaterThanOrEqual(39);
  });
  it("business types include other as last resort", () => {
    expect(BUSINESS_TYPE_OPTIONS.map((b) => b.value)).toContain("other");
  });
});
