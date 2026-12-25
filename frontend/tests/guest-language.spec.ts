/**
 * A guest changes the language of the menu to Arabic with the picker: the page
 * turns right to left, stays that way after a reload, and nothing hangs over
 * the side of the screen.
 *
 * Runs in WebKit and Firefox as well as Chromium (.github/workflows/e2e.yml).
 * SEED: backend/scripts/demo_seed.sql.
 */
import { expect, test } from "@playwright/test";
import { firstDishAddButton, prepareGuestPage } from "./helpers/guest-page";
import { journeysEnabled, TABLE_CODE } from "./helpers/journeys";

test.describe("Guest language", () => {
  test.skip(
    !journeysEnabled,
    "Set PLAYWRIGHT_RUN_JOURNEYS_E2E=1 (requires full stack + demo seed)",
  );

  test("the menu switches to Arabic, right to left", async ({ page }) => {
    await prepareGuestPage(page);
    await page.goto(`/t/${TABLE_CODE}/menu`);
    await expect(firstDishAddButton(page)).toBeVisible({ timeout: 30_000 });

    await page.getByRole("button", { name: /^Change language/ }).click();
    await page.getByRole("option", { name: /العربية/ }).click();

    const html = page.locator("html");
    const bill = page
      .getByTestId("persistent-guest-nav")
      .getByText("الفاتورة", { exact: true });
    const isArabic = async () => {
      await expect(html).toHaveAttribute("dir", "rtl", { timeout: 20_000 });
      await expect(html).toHaveAttribute("lang", "ar");
      await expect(bill).toBeVisible();
    };
    await isArabic();
    // The address follows the words; a reload before that is cut off by it.
    await expect(page).toHaveURL(/[?&]lang=ar/);
    await page.reload();
    await isArabic();
    expect(
      await page.evaluate(
        () =>
          document.documentElement.scrollWidth -
          document.documentElement.clientWidth,
      ),
      "nothing hangs over the side",
    ).toBeLessThanOrEqual(1);
  });
});
