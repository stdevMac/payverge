import type { ShiftNote } from "@/api/logbook";
import { formatShiftNoteDay, latestShiftNoteDays } from "./shiftNotes";

const note = (id: number, day: string) =>
  ({ id, for_date: `${day}T00:00:00Z` }) as ShiftNote;

describe("latestShiftNoteDays", () => {
  it("keeps the last two days that have notes, newest first", () => {
    const days = latestShiftNoteDays([
      note(4, "2026-07-06"),
      note(3, "2026-07-03"),
      note(2, "2026-07-03"),
      note(1, "2026-07-02"),
    ]);
    expect(days.map((d) => [d.day, d.notes.map((n) => n.id)])).toEqual([
      ["2026-07-06", [4]],
      ["2026-07-03", [3, 2]],
    ]);
  });

  it("is empty without notes", () => {
    expect(latestShiftNoteDays([])).toEqual([]);
  });
});

it("formats the filing day without moving it to another date", () => {
  expect(formatShiftNoteDay("2026-07-01", "en")).toBe("Wednesday, Jul 1");
});
