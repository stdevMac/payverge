import { expect, type Page } from "@playwright/test";
import { firstDishAddButton } from "./guest-page";

/** Longer than the time in which the cart ignores a stray second tap. */
const STRAY_TAP_PAUSE_MS = 600;

/**
 * A guest scans the table's QR code, puts the first dish in the cart and sends
 * the order. Returns the dish and the bill it landed on.
 */
export async function orderFirstDish(
  page: Page,
  tableCode: string,
): Promise<{ dish: string; billId: number; orderId: number }> {
  // The landing re-renders while hydrating and when the current-bill card loads
  // above the link, so a first click can be lost; retry until the menu opens.
  await page.goto(`/t/${tableCode}`);
  const browseMenu = page.getByTestId("landing-browse-menu");
  await expect(async () => {
    await browseMenu.click({ timeout: 5_000 });
    await expect(page).toHaveURL(new RegExp(`/t/${tableCode}/menu`), {
      timeout: 5_000,
    });
  }).toPass({ timeout: 30_000 });

  const addButton = firstDishAddButton(page);
  await expect(addButton).toBeVisible({ timeout: 15_000 });
  await addButton.click();
  const cartBar = page.getByTestId("guest-cart-bar").getByRole("button");
  await expect(cartBar).toBeVisible();
  // The bar and the cart ignore a press right after they appear, so that the
  // second half of a double tap does nothing. Press like a person would.
  await page.waitForTimeout(STRAY_TAP_PAUSE_MS);
  await cartBar.click();
  const cart = page
    .getByRole("dialog")
    .filter({ has: page.locator("#guest-cart-heading") });
  const placeOrder = cart.getByTestId("cart-place-order");
  await expect(placeOrder).toBeEnabled({ timeout: 15_000 });
  await page.waitForTimeout(STRAY_TAP_PAUSE_MS);

  // The response names the bill the items landed on: a table with an open bill
  // gets the order on that one.
  const orderResponsePromise = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      new RegExp(`/guest/table/${tableCode}/order$`, "i").test(
        new URL(response.url()).pathname,
      ),
  );
  await placeOrder.click();
  const orderResponse = await orderResponsePromise;
  expect(orderResponse.status(), await orderResponse.text()).toBe(201);
  const placed = (await orderResponse.json()) as {
    bill?: { id?: number };
    order?: { id?: number; bill_id?: number };
  };
  const sent = orderResponse.request().postDataJSON() as {
    items: Array<{ menu_item_name: string; quantity: number }>;
  };
  expect(sent.items).toHaveLength(1);
  const dish = sent.items[0].menu_item_name;
  expect(dish).toBeTruthy();
  const billId = placed.bill?.id ?? placed.order?.bill_id;
  const orderId = placed.order?.id;
  expect(
    typeof billId === "number" && typeof orderId === "number",
    `order response missing ids: ${JSON.stringify(placed)}`,
  ).toBe(true);

  // The cart closes and the order strip names the dish and its status.
  await expect(cart).toHaveCount(0, { timeout: 15_000 });
  const sentOrder = page
    .getByTestId("guest-order-strip")
    .getByTestId("guest-order-progress")
    .filter({ hasText: `1 × ${dish}` })
    .first();
  await expect(sentOrder).toBeVisible({ timeout: 15_000 });
  await expect(sentOrder).toContainText(/Sent|Accepted/);
  return { dish, billId: billId!, orderId: orderId! };
}
