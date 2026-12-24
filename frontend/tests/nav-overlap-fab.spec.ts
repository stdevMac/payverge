import { expect, test } from "@playwright/test";
import { prepareGuestPage } from "./helpers/guest-page";
import { seededTableCode } from "./helpers/journeys";

// Table 1 of the seeded AI venue.
const TABLE_CODE =
  process.env.PLAYWRIGHT_AI_TABLE_CODE || seededTableCode("ai-pro", 1);
const MOBILE = { width: 390, height: 844 };

test("menu — cart bar vs last content at scroll bottom", async ({ page }, testInfo) => {
  await prepareGuestPage(page);
  await page.setViewportSize(MOBILE);

  const response = await page.goto(`/t/${TABLE_CODE}/menu`, {
    waitUntil: "networkidle",
    timeout: 30000,
  });
  expect(response?.status()).toBe(200);
  // A real dish: the server prices the cart, and an unknown one adds a warning.
  await page
    .getByRole("button", { name: /^add(,|\s|$)/i })
    .first()
    .click();
  await expect(page.getByTestId("guest-cart-bar")).toBeVisible();
  await page.waitForTimeout(1500);

  // Scroll to the absolute bottom
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await page.waitForTimeout(500);

  await page.screenshot({
    path: testInfo.outputPath("scroll-bottom-menu-with-cart-bar.png"),
    fullPage: false,
  });

  const measurements = await page.evaluate(() => {
    const nav = document.querySelector<HTMLElement>(
      '[data-testid="persistent-guest-nav"]',
    );
    const bar = document.querySelector<HTMLElement>(
      '[data-testid="guest-cart-bar"]',
    );
    // Content of the page itself: chrome that is pinned to the screen does not
    // scroll with it.
    const isPinned = (el: HTMLElement) => {
      for (let node: HTMLElement | null = el; node; node = node.parentElement) {
        if (["fixed", "sticky"].includes(getComputedStyle(node).position)) {
          return true;
        }
      }
      return false;
    };

    const navRect = nav?.getBoundingClientRect();
    const barRect = bar?.getBoundingClientRect();
    const barButtonRect = bar?.querySelector("button")?.getBoundingClientRect();

    // Find the last leaf content visible on screen
    const SELECTOR = "p, h1, h2, h3, button, a, span, [class*='font-mono']";
    const all = Array.from(document.querySelectorAll(SELECTOR)) as HTMLElement[];
    const candidates = all
      .filter((el) => {
        const r = el.getBoundingClientRect();
        const cs = getComputedStyle(el);
        if (isPinned(el)) return false;
        if (cs.display === "none" || cs.visibility === "hidden") return false;
        // Screen-reader-only text is one pixel wide.
        if (r.width <= 1 || r.height <= 1) return false;
        return r.top < window.innerHeight && r.bottom > 0;
      })
      .sort(
        (a, b) =>
          b.getBoundingClientRect().bottom - a.getBoundingClientRect().bottom,
      );

    const last = candidates[0];
    const lastRect = last?.getBoundingClientRect();
    const classNameStr =
      last && typeof last.className === "string" ? last.className : "";
    const lastTag = last
      ? `${last.tagName.toLowerCase()}${classNameStr ? `.${classNameStr.split(/\s+/).slice(0, 3).join(".")}` : ""}`
      : null;
    const lastText = last?.innerText?.trim().slice(0, 80) || "";

    return {
      viewportHeight: window.innerHeight,
      nav: navRect ? { top: navRect.top, height: navRect.height } : null,
      bar: barRect ? { top: barRect.top, bottom: barRect.bottom } : null,
      barButtonBottom: barButtonRect?.bottom ?? null,
      lastContent: last
        ? {
            tag: lastTag,
            text: lastText,
            bottom: lastRect!.bottom,
            top: lastRect!.top,
          }
        : null,
    };
  });

  console.warn(`menu with cart bar: ${JSON.stringify(measurements, null, 2)}`);

  expect(measurements.bar).not.toBeNull();
  expect(measurements.nav).not.toBeNull();
  // The bar runs down behind the navigation; its button must stay above it.
  expect(measurements.barButtonBottom!).toBeLessThanOrEqual(
    measurements.nav!.top + 1,
  );
  expect(measurements.lastContent).not.toBeNull();
  expect(
    measurements.lastContent!.bottom,
    `"${measurements.lastContent!.text}" is covered by the cart bar`,
  ).toBeLessThanOrEqual(measurements.bar!.top + 1);
});
