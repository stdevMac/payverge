import { guestTableNotFoundHtml } from "./tableNotFoundHtml";

describe("guestTableNotFoundHtml", () => {
  it("uses table-specific copy, not storefront custom-URL copy", () => {
    const html = guestTableNotFoundHtml("en");
    expect(html).toContain("We couldn't find that table");
    expect(html).toContain("table code isn't active");
    expect(html).not.toMatch(/custom URL/i);
    expect(html).not.toMatch(/couldn't find a business/i);
    expect(html).toContain("__PAYVERGE_BUILD__");
    expect(html).toContain("noindex");
    expect(html).toContain("<title>We couldn't find that table | Payverge</title>");
  });

  it("does not mention tables on a venue page", () => {
    const html = guestTableNotFoundHtml("en", "venue");
    expect(html).toContain("This page isn't available right now");
    expect(html).not.toMatch(/table code|QR/i);
  });

  it("uses Spanish table copy for es", () => {
    const html = guestTableNotFoundHtml("es");
    expect(html).toContain("<title>No encontramos esa mesa | Payverge</title>");
    expect(html).toContain("<h1>No encontramos esa mesa");
    expect(html).not.toMatch(/URL personalizada|custom URL/i);
    expect(html).toContain("__PAYVERGE_BUILD__");
  });

  it("carries the instance's own name, escaped", () => {
    const html = guestTableNotFoundHtml("en", "venue", "Fish & Chips OS");
    expect(html).toContain("| Fish &amp; Chips OS</title>");
    expect(html).not.toContain("| Payverge");
  });
});
