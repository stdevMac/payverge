/**
 * Arabic guests read right to left. A class that names a side ("text-left",
 * "ml-2") keeps the English side there, so text drifts away from its icon.
 */
import fs from "fs";
import path from "path";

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

const SIDE_CLASS =
  /(?<![\w-])(?:text-(?:left|right)|-?[mp][lr]-[\w.[]+|border-[lr](?:-\d)?|rounded-(?:[lr]|[tb][lr])(?:-\w+)?)(?![\w-])/g;
const FORWARD_ICON =
  /<(?:ArrowLeft|ArrowRight|ChevronLeft|ChevronRight)\b[^>]*>/g;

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
);
const matches = (pattern: RegExp, bad: (match: string) => boolean) =>
  files.flatMap((file) =>
    (fs.readFileSync(file, "utf8").match(pattern) ?? [])
      .filter(bad)
      .map((match) => `${path.relative(SRC, file)}: ${match}`),
  );

it("uses start and end, not left and right, on guest pages", () => {
  expect(files.length).toBeGreaterThan(50);
  expect(matches(SIDE_CLASS, () => true)).toEqual([]);
});

it("turns every back and forward arrow around in Arabic", () => {
  expect(matches(FORWARD_ICON, (icon) => !icon.includes("rtl:"))).toEqual([]);
});
