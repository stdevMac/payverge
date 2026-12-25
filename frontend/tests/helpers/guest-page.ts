import type { Locator, Page } from "@playwright/test";

/** Record an essential-only consent choice before the app hydrates. */
export async function prepareGuestPage(page: Page): Promise<void> {
  await page.addInitScript(() => {
    window.localStorage.setItem(
      "payverge_cookie_consent",
      JSON.stringify({
        version: 1,
        analytics: false,
        marketing: false,
        decidedAt: new Date().toISOString(),
      }),
    );
  });
}

/**
 * The "Add" button of the first single dish on a table's menu ("Add, Citrus
 * Avocado Toast" on a phone, "Add to Cart, Citrus Avocado Toast" on a wide
 * screen). Bundles are listed first ("Add Core Lunch Combo bundle") and open a
 * sheet of choices instead of going straight to the cart.
 */
export function firstDishAddButton(page: Page): Locator {
  return page.getByRole("button", { name: /^add( to cart)?, /i }).first();
}
