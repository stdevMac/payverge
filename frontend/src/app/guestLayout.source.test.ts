import fs from "fs";
import path from "path";

const read = (file: string) => fs.readFileSync(path.join(process.cwd(), "src", file), "utf8");

/** Layout that jsdom cannot measure, pinned at its source. */
describe("guest page layout", () => {
  it("scrolls what gets the keyboard focus clear of every fixed bar", () => {
    const [rule] = read("app/globals.css").match(
      /html:has\(\[data-testid="persistent-guest-nav"\]\) \{[^}]+\}/,
    )!;
    expect(rule).toContain("scroll-padding-bottom");
    for (const bar of ["guest-nav", "cookie-banner", "guest-order-bar"]) {
      expect(rule).toContain(`var(--${bar}-height`);
    }
  });

  it("makes room for the first Add button on a small phone with the cookie banner", () => {
    expect(read("app/globals.css")).toMatch(
      /max-height: 700px\) \{\s+html\[data-cookie-banner="1"\] \[data-menu-category-heading\]/,
    );
    expect(read("components/guest/GuestMenuViews.tsx")).toContain(
      "data-menu-category-heading",
    );
  });

  it("lets the delivery summary scroll away on a phone", () => {
    const menu = read("components/business-page/PublicMenuDisplay.tsx");
    expect(menu).toContain("mb-8 md:sticky md:top-24");
    expect(menu).not.toMatch(/mb-8 sticky/);
  });

  // A plain text-[...] class loses against text-display-md in the built CSS.
  it("keeps the bill amount on one line on a narrow phone", () => {
    expect(read("app/t/[tableCode]/bill/page.tsx")).toMatch(
      /whitespace-nowrap font-mono text-display-md max-sm:text-\[clamp\(/,
    );
  });

  // Signed out, the page redirects while the server would still render it.
  it("renders the staff home in the browser only", () => {
    expect(read("app/(shop)/staff/home/page.tsx")).toContain("<StaffHomeLoader />");
    expect(read("app/(shop)/staff/home/StaffHomeLoader.tsx")).toContain("ssr: false");
  });

  it("wraps long text on the pay and order buttons", () => {
    const pay = read("components/guest/PaymentSection.tsx").match(/"h-auto min-h-12 w-full[^"]*"/g)!;
    expect(pay).toHaveLength(2);
    for (const classes of pay) expect(classes).toContain("whitespace-normal");
    expect(read("components/delivery/GuestDeliveryCheckout.tsx")).toMatch(
      /whitespace-normal[^"]*"\s+data-testid="place-order-btn"/,
    );
  });
});
