/**
 * Dish names, addresses and amounts keep their Latin letters on an Arabic
 * page. Without a direction of their own, a cut line loses its first words
 * ("...enos en el bife") and a sign moves to the other end of its amount.
 */
import fs from "fs";
import path from "path";
import ts from "typescript";

const SRC = path.resolve(__dirname, "../../..");
const GUEST_FOLDERS = [
  "app/t",
  "app/b",
  "app/delivery",
  "app/reservations",
  "app/scan",
  "app/guest",
  "components/guest",
  "components/business-page",
  "components/chat",
  "components/assistant",
  "components/customer",
  "components/delivery",
  "components/menu",
  "components/navigation",
  "components/notifications",
  "components/payment",
  "components/qr",
  "components/receipt",
  "components/splitting",
  "components/table",
  "components/venue-directory",
];

const CUT_LINE = /(?<![\w-])(?:truncate|line-clamp-\d)(?![\w-])/;
/** Text in the language of the page: a catalogue lookup. */
const PAGE_TEXT =
  /(?:^\(*\s*|\?\s*)(?:t|tString|translate|guestTableName)\(/;
const SIGN = /[-+−≈]\s*$/;
const AMOUNT_CALL = /^(?:fmtCurrency|formatPrice|formatCurrency)\(/;

function sources(folder: string): string[] {
  return fs.readdirSync(folder, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(folder, entry.name);
    if (entry.isDirectory())
      return entry.name === "__tests__" ? [] : sources(full);
    return entry.name.endsWith(".tsx") && !entry.name.includes(".test.")
      ? [full]
      : [];
  });
}

const files = GUEST_FOLDERS.flatMap((folder) =>
  sources(path.join(SRC, folder)),
).map((file) =>
  ts.createSourceFile(
    path.relative(SRC, file),
    fs.readFileSync(file, "utf8"),
    ts.ScriptTarget.Latest,
    true,
    ts.ScriptKind.TSX,
  ),
);

function find(check: (node: ts.Node) => boolean): string[] {
  return files.flatMap((file) => {
    const found: string[] = [];
    const visit = (node: ts.Node) => {
      if (check(node)) {
        const { line } = file.getLineAndCharacterOfPosition(node.getStart());
        found.push(
          `${file.fileName}:${line + 1} ${node.getText().replace(/\s+/g, " ").slice(0, 90)}`,
        );
      }
      ts.forEachChild(node, visit);
    };
    visit(file);
    return found;
  });
}

const attribute = (element: ts.JsxElement, name: string) =>
  element.openingElement.attributes.properties
    .find((prop) => prop.name?.getText() === name)
    ?.getText();

/** Values shown inside an element, at any depth. */
function shownValues(node: ts.Node): string[] {
  if (ts.isJsxExpression(node))
    return node.expression ? [node.expression.getText()] : [];
  if (ts.isJsxElement(node) || ts.isJsxFragment(node))
    return node.children.flatMap(shownValues);
  return [];
}

it("lets a line that is cut off pick the direction of its own text", () => {
  expect(files.length).toBeGreaterThan(50);
  expect(
    find(
      (node) =>
        ts.isJsxElement(node) &&
        CUT_LINE.test(attribute(node, "className") ?? "") &&
        !attribute(node, "dir") &&
        shownValues(node).some((value) => !PAGE_TEXT.test(value)),
    ),
  ).toEqual([]);
});

const isBlank = (node: ts.Node) =>
  ts.isJsxText(node)
    ? node.getText().trim() === ""
    : ts.isJsxExpression(node) && /^\{\s*(["'])\s*\1\s*\}$/.test(node.getText());

const isAmount = (node: ts.Node) =>
  ts.isJsxSelfClosingElement(node)
    ? node.tagName.getText() === "CurrencyPrice"
    : ts.isJsxExpression(node) &&
      AMOUNT_CALL.test(node.expression?.getText() ?? "");

const endsWithSign = (node: ts.Node) =>
  ts.isJsxText(node)
    ? SIGN.test(node.getText())
    : ts.isJsxExpression(node) && /["'][-+−≈]["']/.test(node.getText());

it("keeps a sign and its amount in one piece", () => {
  expect(
    find((node) => {
      if (!isAmount(node)) return false;
      const parent = node.parent;
      if (!ts.isJsxElement(parent) && !ts.isJsxFragment(parent)) return false;
      const before = parent.children
        .slice(0, parent.children.indexOf(node as ts.JsxChild))
        .filter((child) => !isBlank(child))
        .pop();
      return (
        before !== undefined &&
        endsWithSign(before) &&
        !(
          ts.isJsxElement(parent) &&
          parent.openingElement.tagName.getText() === "bdi" &&
          // An Arabic amount starts with a right-to-left mark, which would
          // turn the piece around together with its sign.
          attribute(parent, "dir") === 'dir="ltr"'
        )
      );
    }),
  ).toEqual([]);
  // The same in a template: `-${fmtCurrency(…)}` and `-${value}%`.
  expect(
    find(
      (node) =>
        ts.isTemplateExpression(node) &&
        (/[-−+]["'}]*\$\{(?:fmtCurrency|formatPrice)\(/.test(node.getText()) ||
          /^`[-−+]\$\{[^}]*\}%`$/.test(node.getText())) &&
        !/isolateBidi\(\s*$/.test(
          node
            .getSourceFile()
            .text.slice(Math.max(0, node.getStart() - 40), node.getStart()),
        ),
    ),
  ).toEqual([]);
});
