import { readFileSync } from "node:fs";
import path from "node:path";
import postcss, { type AtRule } from "postcss";

// iOS zooms the page into any focused field whose text is under 16px.
it("shows small form fields at 16px on phones", () => {
  const css = postcss.parse(
    readFileSync(path.join(__dirname, "../globals.css"), "utf8"),
  );
  const rules: string[] = [];
  css.walkRules((rule) => {
    const media = rule.parent as AtRule | undefined;
    const supports = media?.parent as AtRule | undefined;
    if (
      media?.name === "media" &&
      media.params.includes("max-width: 767px") &&
      supports?.name === "supports" &&
      supports.params.includes("-webkit-touch-callout")
    ) {
      rule.walkDecls("font-size", (decl) => {
        rules.push(`${rule.selector} ${decl.value}`);
      });
    }
  });
  expect(rules).toHaveLength(1);
  for (const part of ["input", "textarea", "select", ".text-sm", ".text-xs", "1rem"]) {
    expect(rules[0]).toContain(part);
  }
});
