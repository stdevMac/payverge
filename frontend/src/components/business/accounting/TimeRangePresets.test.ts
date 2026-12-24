import { detectPreset, rangeFor } from "./TimeRangePresets";

describe("reporting presets", () => {
  // 2026-08-02 is a Sunday.
  it("counts from the date it is given, not from the browser clock", () => {
    const today = "2026-08-02";
    expect(rangeFor("today", today)).toEqual({ start: today, end: today });
    expect(rangeFor("week", today)).toEqual({ start: "2026-07-27", end: today });
    expect(rangeFor("month", today)).toEqual({ start: "2026-08-01", end: today });
    expect(rangeFor("30d", today)).toEqual({ start: "2026-07-04", end: today });
    expect(rangeFor("ytd", today)).toEqual({ start: "2026-01-01", end: today });
    expect(rangeFor("week", "2026-08-03").start).toBe("2026-08-03");
  });

  it("recognises a preset, and anything else as custom", () => {
    expect(detectPreset("2026-08-01", "2026-08-02", "2026-08-02")).toBe("month");
    expect(detectPreset("2026-08-01", "2026-08-02", "2026-08-03")).toBe("custom");
  });
});
