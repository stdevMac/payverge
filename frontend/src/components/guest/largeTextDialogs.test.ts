import fs from "fs";
import path from "path";

/**
 * With text at 200% on a small phone the header and footer of these dialogs
 * fill the screen. NextUI then leaves the content no height at all, unless it
 * has a minimum and the dialog itself can scroll.
 */
it.each([
  "app/t/[tableCode]/menu/_components/CartModal.tsx",
  "components/guest/BundleChoices.tsx",
  "components/business-page/PublicMenuDisplay.tsx",
  "components/splitting/GuestBillSplitPanel.tsx",
])("%s keeps its content readable in large text", (file) => {
  const source = fs.readFileSync(path.join(process.cwd(), "src", file), "utf8");
  const dialog = source.slice(source.indexOf('scrollBehavior="inside"'));
  expect(dialog).toMatch(/base: "[^"]*overflow-y-auto/);
  expect(dialog).toMatch(/(body: |<ModalBody className=)"[^"]*min-h-32/);
});

it("leaves the amounts of a share room in large text", () => {
  // Measured at 360 px with 200% text: padding in rem took so much of the
  // screen that amounts and the pay button left their boxes.
  const source = fs.readFileSync(
    path.join(process.cwd(), "src/components/guest/PaymentSection.tsx"),
    "utf8",
  );
  const buttons = source.match(/"h-auto min-h-12 w-full [^"]*"/g) ?? [];
  expect(buttons).toHaveLength(2);
  for (const classes of buttons) {
    expect(classes).toContain("min-w-0");
    expect(classes).toContain("px-[min(1.5rem,7vw)]");
  }
  expect(source).toMatch(/bg-warm-50 p-\[min\(1rem,5vw\)\] text-sm/);
});
