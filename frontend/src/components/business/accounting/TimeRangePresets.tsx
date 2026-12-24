import { useMemo } from "react";

import { shiftDateKey } from "@/utils/businessTime";

export type RangePreset = "today" | "week" | "month" | "30d" | "ytd" | "custom";

interface TimeRangePresetsProps {
  /** Returns the venue's current service date; read when a preset is clicked. */
  today: () => string;
  active: RangePreset;
  onSelect: (preset: RangePreset, start: string, end: string) => void;
  labels: Record<Exclude<RangePreset, "custom">, string> & { custom: string };
  /** Accessible name for the preset group. Falls back to a generic English
   *  string only if the caller doesn't supply a localized one. */
  ariaLabel?: string;
}

/** Preset ranges, counted from the venue's current service date (YYYY-MM-DD). */
export function rangeFor(
  preset: Exclude<RangePreset, "custom">,
  today: string,
): {
  start: string;
  end: string;
} {
  if (preset === "today") return { start: today, end: today };
  if (preset === "week") {
    const day = new Date(`${today}T00:00:00Z`).getUTCDay();
    // Monday-anchored week
    return { start: shiftDateKey(today, day === 0 ? -6 : 1 - day), end: today };
  }
  if (preset === "month") return { start: `${today.slice(0, 7)}-01`, end: today };
  if (preset === "ytd") return { start: `${today.slice(0, 4)}-01-01`, end: today };
  return { start: shiftDateKey(today, -29), end: today };
}

export default function TimeRangePresets({
  today,
  active,
  onSelect,
  labels,
  ariaLabel,
}: TimeRangePresetsProps) {
  const presets = useMemo(
    () =>
      (
        [
          "today",
          "week",
          "month",
          "30d",
          "ytd",
          "custom",
        ] as RangePreset[]
      ).map((preset) => ({ preset, label: labels[preset] })),
    [labels],
  );

  // role="group" + aria-pressed (not tablist/tab): these are toggle buttons
  // that set a date range, not a tab strip with panels, so tablist's arrow-key
  // navigation semantics don't apply. See R3-AC (LOW).
  return (
    <div
      role="group"
      aria-label={ariaLabel ?? "Time range presets"}
      className="flex flex-wrap items-center gap-1.5"
    >
      {presets.map(({ preset, label }) => {
        const isActive = preset === active;
        return (
          <button
            key={preset}
            type="button"
            aria-pressed={isActive}
            onClick={() => {
              if (preset === "custom") {
                onSelect("custom", "", "");
                return;
              }
              const range = rangeFor(preset, today());
              onSelect(preset, range.start, range.end);
            }}
            className={`inline-flex items-center rounded-full border px-3 py-1 text-xs font-medium transition-colors ${
              isActive
                ? "border-brand bg-brand/[0.08] text-brand"
                : "border-warm-200 bg-white text-ink-700 hover:bg-warm-50"
            }`}
          >
            {label}
          </button>
        );
      })}
    </div>
  );
}

export function detectPreset(
  start: string,
  end: string,
  today: string,
): RangePreset {
  for (const preset of ["today", "week", "month", "30d", "ytd"] as const) {
    const r = rangeFor(preset, today);
    if (r.start === start && r.end === end) return preset;
  }
  return "custom";
}
