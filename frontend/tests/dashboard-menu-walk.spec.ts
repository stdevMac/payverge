/**
 * Sign in through the forms, then open every section of the side menu by
 * pressing it, the way an owner does on a new computer.
 *
 * Runs in WebKit and Firefox as well as Chromium (.github/workflows/e2e.yml):
 * a session cookie the browser refuses, or a section that throws in one engine,
 * shows up here. staff-roles.spec.ts checks which sections each role may open.
 *
 * SEED: backend/scripts/demo_seed.sql (manager of demo-core-kitchen).
 * Run: PLAYWRIGHT_RUN_JOURNEYS_E2E=1 npx playwright test dashboard-menu-walk
 */
import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import { prepareGuestPage } from "./helpers/guest-page";
import { journeysEnabled, resolveBusinessId } from "./helpers/journeys";
import { registerVerifiedOwner } from "./helpers/release-owner";
import { FIXED_OTP, seedStaffLoginCode } from "./helpers/staff-login";

const MANAGER = "manager@core-demo.payverge.example";

test.describe("Operator sign-in and side menu", () => {
  test.skip(
    !journeysEnabled,
    "Set PLAYWRIGHT_RUN_JOURNEYS_E2E=1 (requires full stack + demo seed)",
  );

  test("an owner signs in with email and password and stays signed in", async ({
    page,
    playwright,
  }, testInfo) => {
    test.setTimeout(150_000);
    const owner = {
      email: `e2e-${testInfo.project.name}-${Date.now()}@example.test`,
      password: `Pw-${randomUUID()}`,
      name: "E2E Owner",
    };
    const api = await playwright.request.newContext();
    try {
      await registerVerifiedOwner(api, owner);
    } finally {
      await api.dispose();
    }

    await prepareGuestPage(page);
    await page.goto("/dashboard");
    const email = page.getByLabel("Email", { exact: true });
    await email.fill(owner.email);
    await page.getByLabel("Password", { exact: true }).fill(owner.password);
    await page.getByLabel("Password", { exact: true }).press("Enter");
    // An account without a restaurant goes straight to the form for one.
    const signedIn = page.getByRole("heading", {
      name: "Tell us about your restaurant",
    });
    await expect(signedIn).toBeVisible({ timeout: 30_000 });
    await page.reload();
    await expect(signedIn).toBeVisible({ timeout: 30_000 });
    await expect(email).toHaveCount(0);
  });

  test("a manager signs in with a code and opens every section", async ({
    page,
  }) => {
    test.setTimeout(240_000);
    const businessId = await resolveBusinessId();
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    // Only the email is left out: the code is put in the database instead.
    await page.route("**/staff/request-login-code", (route) =>
      route.fulfill({ json: { message: "sent" } }),
    );

    await prepareGuestPage(page);
    await page.goto("/staff/login");
    await page.getByLabel("Enter your email").fill(MANAGER);
    await page.getByRole("button", { name: "Send code" }).click();
    seedStaffLoginCode(MANAGER);
    await page
      .getByLabel("Enter verification code")
      .fill(FIXED_OTP);
    await page
      .getByRole("button", { name: "Sign In", exact: true })
      .click();
    await expect(page).toHaveURL(/\/(business|staff\/home)/, {
      timeout: 30_000,
    });

    // The sign-in may still be on its own way to the staff home page, and
    // Safari then drops this navigation, so ask again.
    await expect(async () => {
      await page.goto(`/business/${businessId}/dashboard?tab=overview`);
      await expect(page.getByTestId("dashboard-shell")).toBeVisible({
        timeout: 15_000,
      });
    }).toPass({ timeout: 60_000 });
    const openMenu = page.getByRole("button", { name: "Open navigation menu" });
    const isPhone = await openMenu.isVisible();
    if (isPhone) await openMenu.click();
    const sections = page
      .getByTestId("dashboard-sidebar-root")
      .locator("nav button.isolate");
    // Overview comes first; the rest follows when the permissions are known.
    await expect(sections.nth(10)).toBeAttached({ timeout: 20_000 });
    const names = await sections.locator("span.truncate").allInnerTexts();

    for (const [index, name] of names.entries()) {
      await test.step(name, async () => {
        const section = sections.nth(index);
        if (isPhone && index > 0) await openMenu.click();
        await section.click();
        await expect(section).toHaveAttribute("aria-current", "page");
        const content = page.locator("[data-dashboard-scroller]");
        await expect(content.getByRole("heading").first()).toBeVisible({
          timeout: 20_000,
        });
        await expect(
          content.locator(".animate-pulse:visible, [aria-busy=true]:visible"),
        ).toHaveCount(0, { timeout: 20_000 });
        await expect(content.getByText(/something went wrong/i)).toHaveCount(0);
        expect(errors, `script error in ${name}`).toEqual([]);
      });
    }
  });
});
