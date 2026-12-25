/** @jest-environment jsdom */
import fs from "fs";
import path from "path";

/** Back must close these, not leave the page; the hook has its own tests. */
it.each([
  "../AiWaiter.tsx",
  "../GuestMenuViews.tsx",
  "../SimpleLanguageSelector.tsx",
  "../../business-page/PublicMenuDisplay.tsx",
])("%s closes on Back", (file) => {
  const source = fs.readFileSync(path.resolve(__dirname, file), "utf8");
  expect(source).toMatch(/useBackToClose\(/);
});
