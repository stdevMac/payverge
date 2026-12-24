import { expect, test, type Browser, type Page } from "@playwright/test";

// The path decides the language of public pages: unprefixed ones are English
// whatever the visitor's cookie says, and /es-ar ones are Argentine Spanish.
// The home page of an instance with several venues is a plain list of them, with
// no language control of its own.
const ROUTES = [
  { path: "/", lang: "en" },
  { path: "/privacy-policy", lang: "en" },
  { path: "/terms-and-conditions", lang: "en" },
  { path: "/refund", lang: "en" },
  { path: "/es-ar", lang: "es-AR" },
  { path: "/es-ar/privacy-policy", lang: "es-AR" },
  { path: "/es-ar/terms-and-conditions", lang: "es-AR" },
  { path: "/es-ar/refund", lang: "es-AR" },
] as const;

const VIEWPORTS = [
  { width: 320, height: 568 },
  { width: 390, height: 844 },
] as const;

async function localeCookie(
  browser: Browser,
  baseURL: string,
  javaScriptEnabled = true,
) {
  const origin = new URL(baseURL);
  const context = await browser.newContext({ javaScriptEnabled });
  await context.addCookies([
    {
      name: "payverge_locale",
      value: "es-AR",
      domain: origin.hostname,
      path: "/",
      sameSite: "Lax",
      secure: origin.protocol === "https:",
    },
  ]);
  return context;
}

function captureFatalBrowserErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(`pageerror: ${error.message}`));
  page.on("console", (message) => {
    if (message.type() === "error") {
      errors.push(`console.error: ${message.text()}`);
    }
  });
  return errors;
}

test.describe("request locale hydration contract", () => {
  for (const viewport of VIEWPORTS) {
    for (const { path: route, lang } of ROUTES) {
      test(`${route} stays ${lang} with an es-AR cookie and without hydration errors at ${viewport.width}px`, async ({
        browser,
        baseURL,
      }) => {
        const appURL = baseURL ?? "http://localhost:3001";
        const target = new URL(route, appURL).toString();

        const ssrContext = await localeCookie(browser, appURL, false);
        const ssrPage = await ssrContext.newPage();
        await ssrPage.setViewportSize(viewport);
        await ssrPage.goto(target, { waitUntil: "domcontentloaded" });
        const ssrLang = await ssrPage.locator("html").getAttribute("lang");
        const ssrHeading = (await ssrPage.locator("h1").first().innerText()).trim();
        await ssrContext.close();

        const hydratedContext = await localeCookie(browser, appURL);
        await hydratedContext.addInitScript(() => {
          // A stale pre-cookie preference must not override request-derived SSR.
          window.localStorage.setItem("locale", "en");
          const snapshots: Array<{ lang: string; heading: string }> = [];
          const capture = () => {
            const next = {
              lang: document.documentElement?.lang ?? "",
              heading: document.querySelector("h1")?.textContent?.trim() ?? "",
            };
            const previous = snapshots[snapshots.length - 1];
            if (
              !previous ||
              previous.lang !== next.lang ||
              previous.heading !== next.heading
            ) {
              snapshots.push(next);
            }
          };
          Object.defineProperty(window, "__legalLocaleSnapshots", {
            value: snapshots,
            configurable: false,
          });
          document.addEventListener("DOMContentLoaded", capture, { once: true });
          new MutationObserver(capture).observe(document, {
            subtree: true,
            childList: true,
            characterData: true,
            attributes: true,
            attributeFilter: ["lang"],
          });
        });
        const page = await hydratedContext.newPage();
        await page.setViewportSize(viewport);
        const browserErrors = captureFatalBrowserErrors(page);
        await page.goto(target, { waitUntil: "networkidle" });

        await expect(page.locator("html")).toHaveAttribute("lang", lang);
        await expect(page.locator("h1").first()).toHaveText(ssrHeading);
        expect(ssrLang).toBe(lang);
        expect(browserErrors).toEqual([]);

        const snapshots = await page.evaluate(
          () =>
            (window as typeof window & {
              __legalLocaleSnapshots?: Array<{
                lang: string;
                heading: string;
              }>;
            }).__legalLocaleSnapshots ?? [],
        );
        const observedLanguages = [
          ...new Set(snapshots.map(({ lang }) => lang).filter(Boolean)),
        ];
        const observedHeadings = [
          ...new Set(snapshots.map(({ heading }) => heading).filter(Boolean)),
        ];
        expect(observedLanguages).toEqual([lang]);
        expect(observedHeadings).toEqual([ssrHeading]);

        if (route !== "/" && route !== "/es-ar") {
          const visibleSwitchers = page.getByRole("button", {
            name: /change language|cambiar idioma/i,
          });
          await expect(visibleSwitchers).toHaveCount(1);
          await expect(visibleSwitchers).toBeVisible();
        }

        await hydratedContext.close();
      });
    }
  }

  test("standalone auth locale control remains visible on desktop", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/forgot-password", { waitUntil: "networkidle" });

    const switcher = page.getByRole("button", {
      name: /change language|cambiar idioma/i,
    });
    await expect(switcher).toHaveCount(1);
    await expect(switcher).toBeVisible();
  });
});
