const OFFLINE_CACHE = "payverge-offline-v3";
const META_CACHE = "payverge-pwa-meta-v1";
const OFFLINE_LOCALE_KEY = "/__pwa_offline_locale__";
const OFFLINE_PAGES = {
  en: "/offline/en.html",
  es: "/offline/es.html",
  "es-AR": "/offline/es-ar.html",
};

// The other guest languages. Their page is cached once the locale is known.
const GUEST_LOCALES = [
  "ar", "da", "de", "fr", "hi", "it", "ja", "ko", "nl",
  "no", "pl", "pt", "ru", "sv", "th", "tr", "vi", "zh",
];

function offlinePage(locale) {
  return OFFLINE_PAGES[locale] || `/offline/${locale}.html`;
}

function normalizeLocale(locale) {
  if (locale === "es-AR" || locale === "es-ar") return "es-AR";
  if (typeof locale === "string" && locale.toLowerCase().startsWith("es")) return "es";
  if (GUEST_LOCALES.includes(locale)) return locale;
  return "en";
}

async function rememberOfflineLocale(rawLocale) {
  const locale = normalizeLocale(rawLocale);
  const meta = await caches.open(META_CACHE);
  await meta.put(OFFLINE_LOCALE_KEY, new Response(locale));
  if (!GUEST_LOCALES.includes(locale)) return;

  const pages = await caches.open(OFFLINE_CACHE);
  if (await pages.match(offlinePage(locale))) return;
  // A failed download leaves the English page as the fallback.
  await pages.addAll([offlinePage(locale)]).catch(() => undefined);
}

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(OFFLINE_CACHE)
      .then((cache) =>
        cache.addAll([
          OFFLINE_PAGES.en,
          OFFLINE_PAGES.es,
          OFFLINE_PAGES["es-AR"],
          "/android-chrome-192x192.png",
        ]),
      )
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) =>
        Promise.all(
          names
            .filter((name) => name.startsWith("payverge-") && name !== OFFLINE_CACHE && name !== META_CACHE)
            .map((name) => caches.delete(name)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("message", (event) => {
  if (event.data?.type !== "SET_OFFLINE_LOCALE") return;

  event.waitUntil(rememberOfflineLocale(event.data.locale));
});

async function offlineLocale() {
  const cache = await caches.open(META_CACHE);
  const stored = await cache.match(OFFLINE_LOCALE_KEY);
  return stored ? normalizeLocale(await stored.text()) : "en";
}

async function offlineResponse() {
  const cache = await caches.open(OFFLINE_CACHE);
  const localized = await cache.match(offlinePage(await offlineLocale()));
  if (localized) return localized;

  const english = await cache.match(OFFLINE_PAGES.en);
  if (english) return english;

  return new Response("Offline", {
    status: 503,
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}

self.addEventListener("fetch", (event) => {
  const { request } = event;
  if (request.mode !== "navigate") return;

  event.respondWith(
    fetch(request).catch(() => offlineResponse()),
  );
});

self.addEventListener("push", (event) => {
  let data = { title: "Payverge", body: "", url: "/app" };
  try {
    if (event.data) data = { ...data, ...event.data.json() };
  } catch {
    // The default notification remains safe when an upstream payload is malformed.
  }

  event.waitUntil(showPush(data));
});

async function showPush(data) {
  const options = {
    body: data.body || "",
    icon: "/android-chrome-192x192.png",
    badge: "/favicon-32x32.png",
    data: { url: data.url || "/app" },
  };
  const title = data.title || "Payverge";
  if (data.kind !== "order_ready" || !(await dashboardVisible(options.data.url))) {
    return self.registration.showNotification(title, options);
  }
  // The open dashboard already says that this food is ready. Browsers end a
  // subscription that shows nothing, so show it without a sound and close it.
  const tag = `ready:${options.data.url}`;
  await self.registration.showNotification(title, { ...options, tag, silent: true });
  const shown = await self.registration.getNotifications({ tag });
  shown.forEach((notification) => notification.close());
}

// The dashboard of the venue the notice is about. Another venue's dashboard does
// not show it, so it must not silence it.
async function dashboardVisible(url) {
  const pages = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  return pages.some((page) => {
    const wanted = new URL(url, page.url).pathname;
    return (
      page.visibilityState === "visible" &&
      /^\/business\/\d+\/dashboard$/.test(wanted) &&
      new URL(page.url).pathname === wanted
    );
  });
}

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(self.clients.openWindow(event.notification.data?.url || "/app"));
});
