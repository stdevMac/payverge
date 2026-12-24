/** @jest-environment node */
import fs from "node:fs";
import path from "node:path";

const SOURCE = fs.readFileSync(path.resolve(__dirname, "page.tsx"), "utf-8");

// An untranslated Latin description on an Arabic page needs its own direction,
// or its full stop lands on the wrong side.
it.each(["offer", "bundle"])(
  "lets the %s description pick its own direction",
  (name) => {
    expect(SOURCE).toMatch(
      new RegExp(`<p dir="auto"[^>]*>\\s*\\{${name}\\.description\\}`),
    );
  },
);
