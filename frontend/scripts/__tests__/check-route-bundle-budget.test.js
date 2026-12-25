/** @jest-environment node */
"use strict";

const fs = require("fs");
const os = require("os");
const path = require("path");
const {
  DASHBOARD_ROUTE,
  measureRouteFiles,
  measureAllRoutes,
} = require("../check-route-bundle-budget");

/** pages: route id -> client modules, each a list of its chunk files. */
function tmpNext(pages, fileSizes, rootMainFiles = []) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "route-budget-"));
  const nextDir = path.join(dir, ".next");
  fs.mkdirSync(nextDir, { recursive: true });
  fs.writeFileSync(
    path.join(nextDir, "build-manifest.json"),
    JSON.stringify({ rootMainFiles }),
  );
  for (const [route, modules] of Object.entries(pages)) {
    const clientModules = Object.fromEntries(
      modules.map((files, i) => [
        `module-${i}`,
        {
          chunks: files.flatMap((f, id) => [
            String(id),
            f.split("/").map(encodeURIComponent).join("/"),
          ]),
        },
      ]),
    );
    const file = path.join(
      nextDir,
      `server/app${route}_client-reference-manifest.js`,
    );
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(
      file,
      `globalThis.__RSC_MANIFEST=(globalThis.__RSC_MANIFEST||{});globalThis.__RSC_MANIFEST[${JSON.stringify(route)}]=${JSON.stringify({ clientModules })};`,
    );
  }
  for (const [rel, size] of Object.entries(fileSizes)) {
    const abs = path.join(nextDir, rel);
    fs.mkdirSync(path.dirname(abs), { recursive: true });
    fs.writeFileSync(abs, Buffer.alloc(size, 0x61));
  }
  return nextDir;
}

describe("measureRouteFiles", () => {
  it("sums statSync sizes and de-dupes repeated chunk paths", () => {
    const nextDir = tmpNext({}, {
      "static/chunks/a.js": 1024,
      "static/chunks/b.js": 2048,
    });
    const m = measureRouteFiles(nextDir, [
      "static/chunks/a.js",
      "static/chunks/b.js",
      "static/chunks/a.js",
    ]);
    expect(m.totalBytes).toBe(3072);
    expect(m.chunkCount).toBe(2);
    expect(m.missing).toBe(0);
  });

  it("counts missing files without throwing", () => {
    const nextDir = tmpNext({}, { "static/chunks/a.js": 100 });
    const m = measureRouteFiles(nextDir, [
      "static/chunks/a.js",
      "static/chunks/gone.js",
    ]);
    expect(m.totalBytes).toBe(100);
    expect(m.missing).toBe(1);
    expect(m.chunkCount).toBe(1);
  });
});

describe("measureAllRoutes", () => {
  it("measures each page's own chunks plus the shared entry", () => {
    const dashboardChunk = `static/chunks/app${DASHBOARD_ROUTE}-1a.js`;
    const otherChunk = "static/chunks/app/(shop)/other/page-2b.js";
    const layoutChunk = "static/chunks/app/(shop)/layout-3c.js";
    const nextDir = tmpNext(
      {
        [DASHBOARD_ROUTE]: [
          ["static/chunks/big.js", dashboardChunk],
          ["static/chunks/layout-only.js", layoutChunk], // not the page's own
        ],
        "/(shop)/other/page": [[otherChunk]],
      },
      {
        "static/chunks/main.js": 100 * 1024,
        "static/chunks/big.js": 5000 * 1024,
        "static/chunks/layout-only.js": 50 * 1024,
        [dashboardChunk]: 1024,
        [otherChunk]: 200 * 1024,
        [layoutChunk]: 1024,
      },
      ["static/chunks/main.js"],
    );
    const m = measureAllRoutes(nextDir);
    expect(m.pageRouteCount).toBe(2);
    expect(m.dashboard.route).toBe(DASHBOARD_ROUTE);
    expect(m.dashboard.chunkCount).toBe(3);
    expect(m.dashboard.missing).toBe(0);
    expect(m.dashboard.totalKiB).toBe(5101);
    // Two routes: the median is the larger one.
    expect(m.medianPageKiB).toBe(5101);
  });

  it("throws when there is no build", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "route-budget-empty-"));
    expect(() => measureAllRoutes(path.join(dir, ".next"))).toThrow(
      /npm run build/,
    );
  });
});
