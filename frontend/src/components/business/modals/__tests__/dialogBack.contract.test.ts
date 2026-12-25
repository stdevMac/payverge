import fs from "fs";
import path from "path";

/** A dialog with a text field must take the Back button: see useBackToClose. */
const ROOTS = [
  "src/components/account",
  "src/components/business",
  "src/components/staff",
];
const EXCEPTIONS: Record<string, string> = {
  "QRCustomizationModal.tsx": "TableManager handles Back for it",
  "MultipleImageUpload.tsx": "the dialog only shows a picture",
  "MenuReviewEditor.tsx": "the dialog only confirms a deletion",
  "BillDisplayMode.tsx": "a full page; its search field is not in a dialog",
};

function sources(dir: string): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === "__tests__" ? [] : sources(full);
    return /\.tsx$/.test(entry.name) && !/\.test\./.test(entry.name) ? [full] : [];
  });
}

it("no dashboard dialog with a text field leaves the page on Back", () => {
  const missing = ROOTS.flatMap(sources).filter((file) => {
    if (EXCEPTIONS[path.basename(file)]) return false;
    const code = fs.readFileSync(file, "utf8");
    return (
      /<(Modal|Drawer|LocalizedModal)\b|role="dialog"/.test(code) &&
      /<\w*(Input|Textarea|input|textarea)\b/.test(code) &&
      !/useBackToClose\(|useDiscardGuard\(/.test(code)
    );
  });
  expect(missing).toEqual([]);
});
