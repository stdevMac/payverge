import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { prepareGuestPage } from "./helpers/guest-page";
import { seededTableCode } from "./helpers/journeys";

// Table 1 of the seeded AI venue.
const TABLE_CODE =
  process.env.PLAYWRIGHT_AI_TABLE_CODE || seededTableCode("ai-pro", 1);

const MOBILE = { width: 390, height: 844 };
const DESKTOP = { width: 1280, height: 900 };

const ROUTES = [
  { name: "01-landing", path: `/t/${TABLE_CODE}` },
  { name: "02-menu", path: `/t/${TABLE_CODE}/menu` },
  { name: "03-bill", path: `/t/${TABLE_CODE}/bill` },
];

async function capture(
  page: Page,
  testInfo: TestInfo,
  route: { name: string; path: string },
  label: string,
) {
  const pageErrors: string[] = [];
  const consoleErrors: string[] = [];
  page.on("pageerror", (e) => pageErrors.push(e.message));
  page.on("console", (msg) => {
    if (msg.type() === "error") consoleErrors.push(msg.text());
  });

  await prepareGuestPage(page);
  const response = await page.goto(route.path, {
    waitUntil: "networkidle",
    timeout: 30000,
  });
  await page.waitForTimeout(1500);

  // Viewport-only — what users actually see at top-of-fold
  await page.screenshot({
    path: testInfo.outputPath(`${label}-${route.name}-fold.png`),
    fullPage: false,
  });
  // Full document — for "scroll the whole thing" review
  await page.screenshot({
    path: testInfo.outputPath(`${label}-${route.name}-full.png`),
    fullPage: true,
  });

  // Shown for review only: a remote demo photo can fail without the page being
  // broken.
  consoleErrors.slice(0, 5).forEach((e) => console.warn(`  ${label}: ${e}`));

  // A tour of error pages is not a tour.
  expect(response?.status(), route.path).toBe(200);
  await expect(page.getByTestId("persistent-guest-nav")).toBeVisible();
  expect(pageErrors, `uncaught errors on ${route.path}`).toEqual([]);
}

test.describe("/t/[tableCode] visual tour", () => {
  for (const route of ROUTES) {
    test(`mobile ${route.name}`, async ({ page }, testInfo) => {
      await page.setViewportSize(MOBILE);
      await capture(page, testInfo, route, "mobile");
    });
    test(`desktop ${route.name}`, async ({ page }, testInfo) => {
      await page.setViewportSize(DESKTOP);
      await capture(page, testInfo, route, "desktop");
    });
  }
});
