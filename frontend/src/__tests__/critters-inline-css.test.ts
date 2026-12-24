import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// Next loads critters only when NEXT_OPTIMIZE_CSS=1, so nothing else notices
// when a package.json override (domutils, css-what, css-select) breaks it.
// Runs in plain Node, as in the build: those packages are ESM-only.
const script = `
  const Critters = require("critters");
  new Critters({ path: process.argv[1], publicPath: "/_next/", logLevel: "silent", reduceInlineStyles: false })
    .process('<html><head><link rel="stylesheet" href="/_next/a.css"></head><body><main id="m" class="used"><p>x</p></main></body></html>')
    .then((html) => process.stdout.write(html));
`;

describe("critters with the overridden CSS selector packages", () => {
  it("inlines the rules a page uses and defers the rest", () => {
    const dir = mkdtempSync(join(tmpdir(), "critters-"));
    try {
      writeFileSync(
        join(dir, "a.css"),
        ".used > p:first-child{color:red}#m{margin:0}.unused{color:blue}",
      );
      const html = execFileSync(process.execPath, ["-e", script, dir], {
        cwd: process.cwd(),
        encoding: "utf8",
      });
      const inlined = html.match(/<style>(.*?)<\/style>/)?.[1] ?? "";
      expect(inlined).toContain(".used > p:first-child");
      expect(inlined).toContain("#m");
      expect(inlined).not.toContain(".unused");
      expect(html).toContain('href="/_next/a.css"');
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});
