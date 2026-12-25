/**
 * A whole visit in the browser: the guest scans the table's code, orders and
 * asks for the bill, the cook approves the order and marks it ready, the waiter
 * records a card payment, and the guest's phone says the bill is paid.
 *
 * Every step is a press on the screen. Runs in WebKit and Firefox as well as
 * Chromium (.github/workflows/e2e.yml), on a table of its own, so the runs do
 * not meet each other.
 *
 * SEED: backend/scripts/demo_seed.sql (staff of demo-core-kitchen).
 * Run: PLAYWRIGHT_RUN_JOURNEYS_E2E=1 npx playwright test table-service-journey
 */
import { expect, test } from "@playwright/test";
import { ensureBusinessOpenForJourney } from "./helpers/delivery-test-setup";
import { orderFirstDish } from "./helpers/guest-order";
import { prepareGuestPage } from "./helpers/guest-page";
import {
  API_BASE,
  journeysEnabled,
  newManagerApi,
  resolveBusinessId,
} from "./helpers/journeys";
import { openStaffPage } from "./helpers/staff-page";

/** Longer than the time in which the kitchen board ignores a second tap. */
const TAP_PAUSE_MS = 900;
const COOK = "kitchen@core-demo.payverge.example";
const WAITER = "server1@core-demo.payverge.example";

test.describe("Table service journey", () => {
  test.skip(
    !journeysEnabled,
    "Set PLAYWRIGHT_RUN_JOURNEYS_E2E=1 (requires full stack + demo seed)",
  );

  let businessId = 0;
  test.beforeAll(async () => {
    businessId = await resolveBusinessId();
    ensureBusinessOpenForJourney(businessId);
  });

  test("order, cook, ask for the bill, pay the waiter, see it paid", async ({
    page: guest,
    browser,
    playwright,
  }, testInfo) => {
    test.setTimeout(180_000);
    const tableName = `E2E ${testInfo.project.name} ${Date.now() % 1_000_000}`;
    const managerApi = await newManagerApi(playwright);
    let tableCode = "";
    try {
      const table = await managerApi.post(
        `${API_BASE}/inside/businesses/${businessId}/tables`,
        { data: { name: tableName, capacity: 2 } },
      );
      expect(table.status(), await table.text()).toBe(201);
      tableCode = String((await table.json()).table_code ?? "");
    } finally {
      await managerApi.dispose();
    }

    await prepareGuestPage(guest);
    const { dish, billId, orderId } = await orderFirstDish(guest, tableCode);

    // The cook sees the ticket, approves it, cooks it and marks it ready.
    const cook = await openStaffPage(browser, playwright, COOK);
    await cook.goto(`/business/${businessId}/dashboard?tab=kitchen`);
    const waiting = cook
      .getByTestId("needs-approval-banner")
      .getByRole("listitem")
      .filter({ has: cook.getByTestId(`needs-approval-title-${orderId}`) });
    await expect(waiting).toContainText(tableName, { timeout: 30_000 });
    await expect(waiting).toContainText(dish);
    await waiting.getByRole("button", { name: "Approve" }).click();
    // One tab per status: this one keeps the ticket in view through all of them.
    await cook.getByRole("tab", { name: /All orders/ }).click();
    const ticket = cook
      .getByRole("article")
      .filter({ hasText: tableName })
      .first();
    // The board ignores a press right after another one, so that the second
    // half of a double tap does nothing. Press like a person would.
    await cook.waitForTimeout(TAP_PAUSE_MS);
    await ticket.getByRole("button", { name: "Start cooking" }).click();
    const markReady = ticket.getByRole("button", { name: "Mark ready" });
    await expect(markReady).toBeEnabled({ timeout: 15_000 });
    await cook.waitForTimeout(TAP_PAUSE_MS);
    await markReady.click();
    await expect(markReady).toHaveCount(0);
    await cook.context().close();

    // The guest's phone followed along, and asks for the bill.
    await expect(guest.getByTestId("guest-order-strip")).toContainText(
      /ready/i,
      { timeout: 45_000 },
    );
    await guest.goto(`/t/${tableCode}/bill`);
    const askForBill = guest.getByTestId("ask-for-bill");
    await askForBill.getByRole("button").click();
    await expect(askForBill.getByRole("status")).toContainText(/told the staff/i);

    // The waiter takes a card payment for the whole bill.
    const waiter = await openStaffPage(browser, playwright, WAITER);
    await waiter.goto(
      `/business/${businessId}/dashboard?tab=bills&billId=${billId}`,
    );
    await waiter
      .getByRole("button", { name: "Record payment" })
      .click({ timeout: 30_000 });
    // The note about the cash drawer arrives late and moves the form, which
    // closes a list that is open: open it again, as the waiter would.
    const method = waiter.getByTestId("record-payment-method");
    await expect(async () => {
      await method.click({ timeout: 3_000 });
      await waiter
        .getByTestId("record-payment-tender-card")
        .click({ timeout: 3_000 });
      await expect(method).toContainText("Card", { timeout: 3_000 });
    }).toPass({ timeout: 30_000 });
    await waiter
      .getByRole("button", { name: "Mark as received" })
      .click();
    await expect(waiter.getByTestId("record-payment-settled")).toBeVisible({
      timeout: 20_000,
    });
    await waiter.context().close();

    // The guest did not reload.
    await expect(guest.getByText("Bill Paid").first()).toBeVisible({
      timeout: 75_000,
    });
    await expect(
      guest.getByRole("heading", { name: "Thank You!" }),
    ).toBeVisible();
  });
});
