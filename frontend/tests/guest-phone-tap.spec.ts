/**
 * A tap on "Add" must put one dish in the cart on a real phone profile. With a
 * phone user agent the button once threw and added nothing, while every
 * desktop test passed.
 *
 * SEED: backend/scripts/demo_seed.sql (see helpers/journeys.ts TABLE_CODE).
 * Run: PLAYWRIGHT_RUN_JOURNEYS_E2E=1 npx playwright test guest-phone-tap \
 *        --project=android-chrome --project=iphone-webkit
 */
import { expect, test } from "@playwright/test";
import { prepareGuestPage } from "./helpers/guest-page";
import { ensureBusinessOpenForJourney } from "./helpers/delivery-test-setup";
import {
  journeysEnabled,
  resolveBusinessId,
  TABLE_CODE,
} from "./helpers/journeys";

const PHONE_PROJECTS = ["android-chrome", "iphone-webkit"];

test.describe("guest menu on a phone", () => {
  test.skip(
    !journeysEnabled,
    "Set PLAYWRIGHT_RUN_JOURNEYS_E2E=1 (requires full stack + demo seed)",
  );
  test.beforeAll(async () => {
    ensureBusinessOpenForJourney(await resolveBusinessId());
  });

  test("tapping Add puts one dish in the cart and opens no sheet", async ({
    page,
  }, testInfo) => {
    test.skip(
      !PHONE_PROJECTS.includes(testInfo.project.name),
      "Needs a phone profile",
    );
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await prepareGuestPage(page);
    await page.goto(`/t/${TABLE_CODE}/menu`);

    const add = page.getByRole("button", { name: /^add(,|\s|$)/i }).first();
    await expect(add).toBeVisible({ timeout: 15_000 });
    await add.tap();

    const cartBar = page.getByTestId("guest-cart-bar").getByRole("button");
    await expect(cartBar).toBeVisible();
    await expect(cartBar).toContainText(/^\s*1\s*View cart/i);
    await expect(page.getByRole("dialog")).toHaveCount(0);
    expect(errors).toEqual([]);

    // Nothing may float over the dishes: every "Add" on screen, away from the
    // two bars, must be what a finger hits.
    const covered = await page.evaluate(() => {
      const top =
        document
          .querySelector('[data-testid="guest-menu-chrome"]')
          ?.getBoundingClientRect().bottom ?? 0;
      const bottom =
        document
          .querySelector('[data-testid="guest-cart-bar"]')
          ?.getBoundingClientRect().top ?? window.innerHeight;
      return Array.from(document.querySelectorAll("button"))
        .filter((button) =>
          /^add/i.test(button.getAttribute("aria-label") ?? ""),
        )
        .filter((button) => {
          const box = button.getBoundingClientRect();
          if (box.top < top || box.bottom > bottom) return false;
          const hit = document.elementFromPoint(
            box.left + box.width / 2,
            box.top + box.height / 2,
          );
          return !button.contains(hit);
        }).length;
    });
    expect(covered).toBe(0);
  });
});
