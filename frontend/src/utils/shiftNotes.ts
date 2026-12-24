import type { ShiftNote } from "@/api/logbook";
import { formatBusinessDateTime } from "./businessTime";

export interface ShiftNoteDay {
  /** YYYY-MM-DD, the day the notes were filed under. */
  day: string;
  notes: ShiftNote[];
}

/**
 * The last two days that have notes, newest first: the current day plus the one
 * the next shift takes over from, also when the venue was closed in between.
 */
export function latestShiftNoteDays(notes: ShiftNote[]): ShiftNoteDay[] {
  const byDay = new Map<string, ShiftNote[]>();
  for (const note of notes) {
    const day = note.for_date.slice(0, 10);
    byDay.set(day, [...(byDay.get(day) ?? []), note]);
  }
  return Array.from(byDay, ([day, dayNotes]) => ({ day, notes: dayNotes }))
    .sort((a, b) => b.day.localeCompare(a.day))
    .slice(0, 2);
}

/** "Wednesday, Jul 1". A filing day is a calendar date, so no timezone moves it. */
export function formatShiftNoteDay(day: string, locale: string): string {
  return formatBusinessDateTime(day, locale, "UTC", {
    weekday: "long",
    month: "short",
    day: "numeric",
  });
}
