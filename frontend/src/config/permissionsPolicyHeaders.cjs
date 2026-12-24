/**
 * Permissions-Policy per route. next.config.mjs appends this to `headers()`.
 * CommonJS (.cjs) for the same reason as routeAliasRedirects.cjs.
 *
 * The camera is off everywhere except the two pages that scan with it, and
 * there only for the app's own origin. A browser applies the policy of the
 * document it loaded, not of a later client-side route, so links to these
 * pages must be plain <a> elements (a full page load), never next/link.
 */

const LOCALE = "/:locale(es|es-ar)?";

// Guest QR scanner and the phone room scan.
const CAMERA_ROUTES = [`${LOCALE}/scan`, `${LOCALE}/space-scan/:path*`];

function permissionsPolicy(camera) {
  return {
    key: "Permissions-Policy",
    value: `camera=${camera}, microphone=(), geolocation=()`,
  };
}

/** Next applies the last matching rule for a key, so the exceptions go last. */
function permissionsPolicyHeaders() {
  return [
    { source: "/(.*)", headers: [permissionsPolicy("()")] },
    ...CAMERA_ROUTES.map((source) => ({
      source,
      headers: [permissionsPolicy("(self)")],
    })),
  ];
}

module.exports = { permissionsPolicyHeaders };
