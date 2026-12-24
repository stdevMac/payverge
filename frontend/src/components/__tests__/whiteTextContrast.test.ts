import fs from "fs";
import path from "path";

/**
 * White text needs 4.5:1. Emerald and amber reach it at 700 (5.48 and 5.02);
 * at 600 they give 3.77 and 3.19. Icon-only badges need 3:1 and are listed.
 */
const ICON_ONLY = new Set([
  "components/business/shared/SetupChecklist.tsx",
  "app/delivery/[deliveryNumber]/track/page.tsx",
]);
const src = path.join(__dirname, "..", "..");

function tsxFiles(dir: string): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === "__tests__" ? [] : tsxFiles(full);
    return /\.tsx$/.test(entry.name) && !/\.test\./.test(entry.name) ? [full] : [];
  });
}

it("puts white text only on emerald and amber shades that are dark enough", () => {
  const offenders = ["components", "app"]
    .flatMap((dir) => tsxFiles(path.join(src, dir)))
    .flatMap((file) =>
      fs
        .readFileSync(file, "utf8")
        .split("\n")
        .filter(
          (line) =>
            /(?<![\w:-])bg-(emerald|amber)-[1-6]00(?![\w/])/.test(line) &&
            /(?<![\w:-])text-white(?![\w/])/.test(line),
        )
        .map(() => path.relative(src, file)),
    );
  expect(offenders.filter((file) => !ICON_ONLY.has(file))).toEqual([]);
});

it("gives the kitchen display's Ready button a dark background", () => {
  const kds = fs.readFileSync(
    path.join(src, "components/business/KitchenDisplayMode.tsx"),
    "utf8",
  );
  const ready = kds.slice(kds.indexOf('order.status === "in_kitchen" && ('));
  expect(ready.slice(0, ready.indexOf("actions.ready"))).toMatch(
    /bg-emerald-700 [^"]*text-white/,
  );
});
