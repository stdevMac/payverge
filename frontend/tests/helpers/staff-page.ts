import {
  devices,
  type Browser,
  type Page,
  type PlaywrightWorkerArgs,
} from "@playwright/test";
import { API_BASE } from "./journeys";
import { prepareGuestPage } from "./guest-page";
import { loginStaff } from "./staff-login";

/**
 * A signed-in staff member on the restaurant's own computer: a desktop window
 * in the browser under test, also when the guest's project is a phone.
 */
export async function openStaffPage(
  browser: Browser,
  playwright: PlaywrightWorkerArgs["playwright"],
  email: string,
): Promise<Page> {
  const desktop =
    devices[
      browser.browserType().name() === "webkit"
        ? "Desktop Safari"
        : browser.browserType().name() === "firefox"
          ? "Desktop Firefox"
          : "Desktop Chrome"
    ];
  const context = await browser.newContext({
    viewport: desktop.viewport,
    userAgent: desktop.userAgent,
    deviceScaleFactor: 1,
    // Firefox refuses isMobile, even when it is false.
    ...(browser.browserType().name() === "firefox" ? {} : { isMobile: false }),
    hasTouch: false,
  });
  const api = await playwright.request.newContext({ baseURL: API_BASE });
  try {
    await loginStaff(api, email);
    await context.addCookies((await api.storageState()).cookies);
  } finally {
    await api.dispose();
  }
  const page = await context.newPage();
  await prepareGuestPage(page);
  return page;
}
