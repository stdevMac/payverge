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

  it.each(["bill.updated", "bill.closed"])(
    "%s keeps tickets that are being made and reloads for every role",
    (type) => {
      const start = SOURCE.indexOf(`case "${type}": {`);
      const body = SOURCE.slice(start, SOURCE.indexOf("break;", start));
      expect(body).toMatch(/dropSettledBillOrders\(prev, \w+(, paid)?,?\)/);
      expect(body).toMatch(
        /loadFloorOccupancyRef\.current\(\);[^;]*scheduleGlobalBillsReconcile\(\);/,
      );
      expect(body).not.toMatch(/delete next\[/);
    },
  );

  it("keeps the table of an updated order and warns the kitchen of live cuts only", () => {
    expect(SOURCE).toMatch(/setGlobalOrders\(\(prev\) => applyOrderUpdate\(prev, order\)\)/);
    expect(SOURCE).toMatch(/globalOrdersCapped=\{liveOrdersCapped\}/);
  });

  it("reloads the bill list when a reservation is seated", () => {
    expect(SOURCE).toMatch(
      /reservation\.status === "seated"\) scheduleGlobalBillsReconcile\(\)/,
    );
  });

  it.each(["order.created", "bill.created"])("%s names the table", (type) => {
    const start = SOURCE.indexOf(`case "${type}": {`);
    expect(SOURCE.slice(start, SOURCE.indexOf("break;", start))).toMatch(
      /withTableName\([^;]*tableNamesRef\.current/,
    );
  });

  it("gives staff the venue currency", () => {
    expect(SOURCE).toMatch(/default_currency: business\?\.default_currency/);
    expect(SOURCE).toMatch(/display_currency: business\?\.display_currency/);
    expect(SOURCE).not.toMatch(/currency=\{finalBusiness\??\.default_currency/);
  });
});
