import fs from "fs";
import path from "path";

describe("root layout wires cookie consent globally", () => {
  const layout = fs.readFileSync(
    path.join(process.cwd(), "src/app/layout.tsx"),
    "utf8",
  );

  it("imports the CookieConsentProvider", () => {
    expect(layout).toMatch(
      /import\s+\{\s*CookieConsentProvider\s*\}\s+from\s+["']@\/contexts\/CookieConsentContext["']/,
    );
  });

  it("imports the CookieConsent banner", () => {
    expect(layout).toMatch(
      /import\s+\{?\s*CookieConsent\s*\}?\s+from\s+["']@\/components\/CookieConsent["']/,
    );
  });

  it("renders the provider and the banner inside the translation provider", () => {
    expect(layout).toMatch(/<CookieConsentProvider>/);
    expect(layout).toMatch(/<CookieConsent requestLocale=\{localeHeader\} \/>/);
  });

  it("puts the banner after the skip link and before the page in the Tab order", () => {
    const at = (tag: string) => layout.lastIndexOf(`<${tag}`);
    expect(at("CookieConsent ")).toBeGreaterThan(at("SkipToMainLink"));
    expect(at("CookieConsent ")).toBeLessThan(at("DemoBanner"));
    expect(layout).toContain("<DemoBanner requestLocale={localeHeader} />");
    expect(at("CookieConsent ")).toBeLessThan(layout.lastIndexOf("{children}"));
  });
});
