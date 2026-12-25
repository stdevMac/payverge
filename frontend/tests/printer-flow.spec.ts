// frontend/tests/printer-flow.spec.ts
//
// Wave 4 PRINT e2e — browser queue leadership + confirm flow.
// Requires a seeded business with operator access. Specs skip cleanly when
// PLAYWRIGHT_RUN_PRINT_E2E is not set so CI without a live stack does not flake.
import { test, expect } from "@playwright/test";

import { prepareGuestPage } from "./helpers/guest-page";
import { installPrintDialogStub } from "./helpers/print-dialog-fixture";
import {
  authenticatedPrintAPI,
  ensureBrowserPrinter,
  queueBillPrint,
} from "./helpers/print-station";
import {
  API_BASE,
  MANAGER_EMAIL,
  resolveBusinessId,
} from "./helpers/journeys";

const STAFF_EMAIL =
  process.env.PLAYWRIGHT_OPERATOR_EMAIL || MANAGER_EMAIL;
const runLive = process.env.PLAYWRIGHT_RUN_PRINT_E2E === "1";

// A station that is not the leader yet looks again after 30 s, then the stubbed
// print dialog is given 5 s to close.
const STATION_PICKUP_MS = 60_000;

let businessId = 0;

test.beforeAll(async () => {
  if (!runLive) return;
  businessId = process.env.PLAYWRIGHT_BUSINESS_ID
    ? Number(process.env.PLAYWRIGHT_BUSINESS_ID)
    : await resolveBusinessId();
});

const assignPrintStation = (
  context: import("@playwright/test").BrowserContext,
  printerId: number,
) =>
  context.addInitScript(
    ({ businessId: stationBusinessId, printerId: selectedPrinterId }) => {
      localStorage.setItem(
        `payverge_print_station:${stationBusinessId}`,
        String(selectedPrinterId),
      );
    },
    { businessId, printerId },
  );

/** The station's confirm panel; other dialogs can be open on the dashboard. */
const confirmPanel = (page: import("@playwright/test").Page) =>
  page.getByRole("dialog", { name: "Confirm print" });

test.describe("printer flow (Wave 4 browser agent)", () => {
  test.skip(
    !runLive,
    "Set PLAYWRIGHT_RUN_PRINT_E2E=1 (requires full stack + demo seed)",
  );

  test("exactly one of two tabs claims a job; confirm reaches printed", async ({
    browser,
    playwright,
  }) => {
    test.setTimeout(120_000);

    const ctx1 = await browser.newContext();
    const ctx2 = await browser.newContext();
    const api = await authenticatedPrintAPI(
      playwright,
      ctx1,
      API_BASE,
      STAFF_EMAIL,
    );
    await ctx2.addCookies((await api.storageState()).cookies);

    try {
      await ensureBrowserPrinter(api, businessId, API_BASE);
      const { jobId, printerId } = await queueBillPrint(
        api,
        businessId,
        API_BASE,
      );
      await assignPrintStation(ctx1, printerId);
      await assignPrintStation(ctx2, printerId);

      const page1 = await ctx1.newPage();
      const page2 = await ctx2.newPage();
      await prepareGuestPage(page1);
      await prepareGuestPage(page2);
      const sawPrint1 = await installPrintDialogStub(page1);
      const sawPrint2 = await installPrintDialogStub(page2);

      await page1.goto(`/business/${businessId}/dashboard`);
      await page2.goto(`/business/${businessId}/dashboard`);

      // Only the tab holding the job asks for confirmation.
      await expect
        .poll(
          async () =>
            (await confirmPanel(page1).count()) +
            (await confirmPanel(page2).count()),
          { timeout: STATION_PICKUP_MS },
        )
        .toBe(1);
      const holder = (await confirmPanel(page1).count()) ? page1 : page2;
      await expect(confirmPanel(holder)).toContainText(`Job #${jobId}`);

      const p1 = await sawPrint1();
      const p2 = await sawPrint2();
      // Leadership failure if both tabs printed the same job.
      expect(Number(p1) + Number(p2)).toBe(1);

      await confirmPanel(holder)
        .getByRole("button", { name: "Printed", exact: true })
        .click();

      await expect
        .poll(
          async () => {
            const r = await api.get(
              `${API_BASE}/inside/businesses/${businessId}/print/jobs?status=printed`,
            );
            if (!r.ok()) return false;
            const body = await r.json();
            const items: Array<{ id: number; status: string }> =
              body.items ?? [];
            return items.some((j) => j.id === jobId && j.status === "printed");
          },
          { timeout: 15_000 },
        )
        .toBeTruthy();
    } finally {
      await api.dispose();
      await ctx1.close();
      await ctx2.close();
    }
  });

  test("lease recovers after leader tab crash", async ({
    browser,
    playwright,
  }) => {
    test.setTimeout(240_000);
    const ctxLeader = await browser.newContext();
    const ctxFollower = await browser.newContext();
    const api = await authenticatedPrintAPI(
      playwright,
      ctxLeader,
      API_BASE,
      STAFF_EMAIL,
    );
    await ctxFollower.addCookies((await api.storageState()).cookies);

    try {
      await ensureBrowserPrinter(api, businessId, API_BASE);
      const { jobId, printerId } = await queueBillPrint(
        api,
        businessId,
        API_BASE,
      );
      await assignPrintStation(ctxLeader, printerId);
      await assignPrintStation(ctxFollower, printerId);

      const leader = await ctxLeader.newPage();
      await prepareGuestPage(leader);
      await installPrintDialogStub(leader);
      await leader.goto(`/business/${businessId}/dashboard`);

      await expect(
        leader.getByText(new RegExp(`Job #${jobId}\\b`)),
      ).toBeVisible({ timeout: STATION_PICKUP_MS });

      await ctxLeader.close();

      const follower = await ctxFollower.newPage();
      await prepareGuestPage(follower);
      await installPrintDialogStub(follower);
      await follower.goto(`/business/${businessId}/dashboard`);

      // Reclaim runs on next claim once the lease expires (DefaultBrowserLease).
      await expect(confirmPanel(follower)).toContainText(`Job #${jobId}`, {
        timeout: 120_000,
      });
      await confirmPanel(follower)
        .getByRole("button", { name: "Printed", exact: true })
        .click();

      await expect
        .poll(
          async () => {
            const r = await api.get(
              `${API_BASE}/inside/businesses/${businessId}/print/jobs?status=printed`,
            );
            if (!r.ok()) return false;
            const body = await r.json();
            const items: Array<{ id: number }> = body.items ?? [];
            return items.some((j) => j.id === jobId);
          },
          { timeout: 20_000 },
        )
        .toBeTruthy();
    } finally {
      await api.dispose();
      await ctxFollower.close().catch(() => undefined);
    }
  });

  test("permission loss stops the agent tray", async ({
    page,
    playwright,
    context,
  }) => {
    const api = await authenticatedPrintAPI(
      playwright,
      context,
      API_BASE,
      STAFF_EMAIL,
    );
    test.setTimeout(120_000);
    let jobId = 0;
    try {
      await ensureBrowserPrinter(api, businessId, API_BASE);
      const job = await queueBillPrint(api, businessId, API_BASE);
      jobId = job.jobId;
      await assignPrintStation(context, job.printerId);
      await prepareGuestPage(page);
      await installPrintDialogStub(page);
      await page.goto(`/business/${businessId}/dashboard`);
      // An idle station stays out of the way; one with work shows its tray,
      // which the confirm panel replaces once the print dialog closes.
      const agent = page
        .getByTestId("print-station-tray")
        .or(confirmPanel(page));
      await expect(agent).toBeVisible({ timeout: STATION_PICKUP_MS });

      await context.clearCookies();
      await page.reload();
      // Prove the page settled signed out before asserting the tray is gone.
      await expect(page).not.toHaveURL(/\/business\/\d+\/dashboard/, {
        timeout: 30_000,
      });
      await expect(agent).toHaveCount(0);
    } finally {
      if (jobId) {
        await api.post(
          `${API_BASE}/inside/businesses/${businessId}/print/jobs/${jobId}/cancel`,
          { data: {} },
        );
      }
      await api.dispose();
    }
  });
});

test.describe("printer settings (Sprint 1)", () => {
  test.skip(!runLive, "Set PLAYWRIGHT_RUN_PRINT_E2E=1");

  test("operator can add a browser printer", async ({
    page,
    playwright,
    context,
  }) => {
    const api = await authenticatedPrintAPI(
      playwright,
      context,
      API_BASE,
      STAFF_EMAIL,
    );
    try {
      await page.goto(`/business/${businessId}/settings/printers`);
      await page
        .getByRole("button", { name: /add a printer|add printer/i })
        .first()
        .click();
      const printerName = `E2E Front Settings ${Date.now()}`;
      // The title names the printer once it is saved.
      const wizard = page.getByRole("dialog", {
        name: /^Add a printer$| is added$/,
      });
      await wizard.getByLabel(/printer name/i).fill(printerName);
      await wizard.getByRole("button", { name: "Add printer" }).click();
      // The wizard stays open to ask whether this device does the printing.
      await expect(wizard.getByText(`${printerName} is added`)).toBeVisible();
      await expect(wizard.getByText("Print from this device?")).toBeVisible();
      await wizard.getByRole("button", { name: "Not now" }).click();
      await expect(wizard).toHaveCount(0);
      // Saved on the server, not only shown.
      await page.reload();
      await expect(page.getByText(printerName).first()).toBeVisible();
    } finally {
      await api.dispose();
    }
  });
});
