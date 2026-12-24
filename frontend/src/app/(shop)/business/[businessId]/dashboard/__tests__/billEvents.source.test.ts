/** @jest-environment node */
import fs from "node:fs";
import path from "node:path";

const SOURCE = fs.readFileSync(path.resolve(__dirname, "../page.tsx"), "utf-8");

/** Wiring only: which events need a reload is tested with the helper. */
describe("dashboard bill events", () => {
  it.each(["bill.created", "bill.updated"])(
    "%s reloads the bill list before anything can return",
    (type) => {
      expect(SOURCE).toMatch(
        new RegExp(
          `case "${type}": \\{\\s*if \\(billEventNeedsReload\\(type, data\\)\\) scheduleGlobalBillsReconcile\\(\\);`,
        ),
      );
    },
  );

  it("reloads the bill list when a reservation is seated", () => {
    expect(SOURCE).toMatch(
      /reservation\.status === "seated"\) scheduleGlobalBillsReconcile\(\)/,
    );
  });

  it("gives staff the venue currency", () => {
    expect(SOURCE).toMatch(/default_currency: business\?\.default_currency/);
    expect(SOURCE).toMatch(/display_currency: business\?\.display_currency/);
    expect(SOURCE).not.toMatch(/currency=\{finalBusiness\??\.default_currency/);
  });
});
