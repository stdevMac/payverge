import type {
  APIRequestContext,
  BrowserContext,
  PlaywrightWorkerArgs,
} from "@playwright/test";

import { loginStaff } from "./staff-login";

const APP_ORIGIN = new URL(
  process.env.PLAYWRIGHT_BASE_URL || "http://localhost:3000",
).origin;

export async function authenticatedPrintAPI(
  playwright: PlaywrightWorkerArgs["playwright"],
  context: BrowserContext,
  apiBase: string,
  staffEmail: string,
): Promise<APIRequestContext> {
  const api = await playwright.request.newContext({
    baseURL: apiBase,
    // Writes authenticated by a cookie are refused without a trusted Origin.
    extraHTTPHeaders: { Origin: APP_ORIGIN },
  });
  await loginStaff(api, staffEmail);
  const state = await api.storageState();
  await context.addCookies(state.cookies);
  return api;
}

export async function ensureBrowserPrinter(
  api: APIRequestContext,
  businessId: number,
  apiBase: string,
): Promise<number> {
  const list = await api.get(
    `${apiBase}/inside/businesses/${businessId}/printers`,
  );
  if (!list.ok()) throw new Error(`printer list failed: ${list.status()}`);
  const body = await list.json();
  const items: Array<{
    id: number;
    role: string;
    transport: string;
    enabled: boolean;
  }> = body.items ?? body ?? [];
  const existing = items.find(
    (printer) =>
      printer.role === "bill" &&
      printer.transport === "browser" &&
      printer.enabled,
  );
  if (existing) return existing.id;

  const created = await api.post(
    `${apiBase}/inside/businesses/${businessId}/printers`,
    {
      data: {
        name: "E2E Browser Station",
        role: "bill",
        transport: "browser",
        paper_width_mm: 80,
      },
    },
  );
  if (!created.ok()) {
    throw new Error(`printer create failed: ${created.status()}`);
  }
  const printer = await created.json();
  return Number(printer.id);
}

/**
 * Cancel what earlier specs left in the queue. A station shows one job at a time
 * until staff confirm it, so a leftover receipt would hide the job under test.
 */
async function cancelOpenJobs(
  api: APIRequestContext,
  businessId: number,
  apiBase: string,
): Promise<void> {
  const jobsUrl = `${apiBase}/inside/businesses/${businessId}/print/jobs`;
  const list = await api.get(`${jobsUrl}?limit=100`);
  if (!list.ok()) throw new Error(`print job list failed: ${list.status()}`);
  const jobs = ((await list.json()).items ?? []) as Array<{
    id: number;
    status: string;
  }>;
  const done = ["printed", "cancelled", "failed_permanent"];
  for (const job of jobs.filter(({ status }) => !done.includes(status))) {
    const cancelled = await api.post(`${jobsUrl}/${job.id}/cancel`);
    // 409: the job finished in the meantime.
    if (!cancelled.ok() && cancelled.status() !== 409) {
      throw new Error(`cancel job ${job.id} failed: ${cancelled.status()}`);
    }
  }
}

/**
 * Queue a real bill print, as the only open job. The printer "Test" endpoint is no substitute: a
 * browser test print is shown by the settings page and never stored.
 */
export async function queueBillPrint(
  api: APIRequestContext,
  businessId: number,
  apiBase: string,
): Promise<{ jobId: number; printerId: number }> {
  await cancelOpenJobs(api, businessId, apiBase);
  const open = await api.get(
    `${apiBase}/inside/businesses/${businessId}/bills/open`,
  );
  if (!open.ok()) throw new Error(`open bills failed: ${open.status()}`);
  const bill = ((await open.json()).bills as Array<{ id: number }>)[0];
  if (!bill) throw new Error("the seeded venue has no open bill to print");

  const created = await api.post(
    `${apiBase}/inside/businesses/${businessId}/print/jobs`,
    { data: { kind: "bill", source_type: "bill", source_id: bill.id } },
  );
  if (!created.ok()) {
    throw new Error(
      `print job failed: ${created.status()} ${await created.text()}`,
    );
  }
  const job = (await created.json()) as {
    id: number;
    status: string;
    printer_id: number | null;
  };
  if (job.status !== "routed" || !job.printer_id) {
    throw new Error(`print job ${job.id} was not routed: ${job.status}`);
  }
  return { jobId: Number(job.id), printerId: Number(job.printer_id) };
}
