/** @jest-environment node */
import fs from "node:fs";
import path from "node:path";

const SOURCE = fs.readFileSync(path.resolve(__dirname, "../page.tsx"), "utf-8");

describe("dashboard page wiring", () => {
  it("loads every section again after the venue's name, currency or timezone changes", () => {
    expect(SOURCE).toMatch(
      /handleVenueSaved = useCallback\(\(\) => \{\s*void queryClient\.invalidateQueries\(\);/,
    );
    expect(SOURCE.match(/onSaved=\{handleVenueSaved\}/g)).toHaveLength(2);
  });

  // Staff get a venue put together here; what is left out silently counts as
  // UTC, US dollars or a day that starts at midnight.
  it("gives staff the venue's timezone, service day and currency", () => {
    for (const field of [
      "timezone",
      "service_day_start_minute",
      "default_currency",
      "display_currency",
    ]) {
      expect(SOURCE).toContain(`${field}: business?.${field},`);
    }
  });

  // The warning is null for a blocked stream that needs no message, and
  // "warnings.null" was shown as text.
  it("shows no live-updates bar without a warning to put in it", () => {
    expect(SOURCE).toMatch(/\{sseBlocked && liveUpdatesWarning \? \(/);
  });
});
