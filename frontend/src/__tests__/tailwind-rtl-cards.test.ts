import postcss from "postcss";
import tailwindcss from "tailwindcss";
import config from "../../tailwind.config";

/** Styles for a page that uses these classes, without Tailwind's own reset. */
async function css(classes: string): Promise<postcss.Root> {
  const result = await postcss([
    tailwindcss({
      ...config,
      content: [{ raw: `<p class="${classes}"></p>` }],
    }),
  ]).process("@tailwind base; @tailwind utilities;", { from: undefined });
  return result.root as postcss.Root;
}

const declared = (root: postcss.Root, selector: string) => {
  const found: string[] = [];
  root.walkRules((rule) => {
    if (rule.selectors.includes(selector))
      rule.walkDecls((decl) => {
        found.push(`${decl.prop}: ${decl.value}`);
      });
  });
  return found;
};

it("starts the text of a NextUI card on the right in Arabic", async () => {
  // CardBody ships with "text-left", which no class of ours can be seen to say.
  const root = await css("text-left truncate");
  expect(declared(root, '[dir="rtl"] .text-left')).toEqual([
    "text-align: start",
  ]);
  // A Latin name in a cut line reads left to right but stays at its icon.
  expect(declared(root, '[dir="rtl"] .truncate[dir="auto"]')).toEqual([
    "text-align: right",
  ]);
});
