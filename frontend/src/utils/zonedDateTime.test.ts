import {
  instantToWallTime,
  nextBookableWallTime,
  switchWallTimeZone,
  wallTimeRange,
  wallTimeToInstant,
} from "./zonedDateTime";

describe("zonedDateTime", () => {
  it("interprets a restaurant wall clock in the business timezone", () => {
    expect(
      wallTimeToInstant("2026-07-18T15:00", "America/New_York").toISOString(),
    ).toBe("2026-07-18T19:00:00.000Z");
  });

  it("switches entry modes without changing the instant", () => {
    expect(
      switchWallTimeZone(
        "2026-07-18T15:00",
        "America/New_York",
        "America/Argentina/Buenos_Aires",
      ),
    ).toBe("2026-07-18T16:00");
  });

  it("rejects a wall time skipped by daylight saving", () => {
    expect(() =>
      wallTimeToInstant("2026-03-08T02:30", "America/New_York"),
    ).toThrow("wall_time_does_not_exist");
  });

  it("rounds the first bookable instant before formatting in the chosen zone", () => {
    expect(
      nextBookableWallTime(
        new Date("2026-07-18T18:07:00.000Z"),
        30,
        30,
        "America/New_York",
      ),
    ).toBe("2026-07-18T15:00");
  });

  // L1-17: when now+minAdvance falls outside operating hours, roll to next open.
  it("rolls a late-night candidate forward to the next open operating slot", () => {
    // 22:07 America/New_York + 30 min advance → 22:30, past a 11:00-22:00 window.
    // Must land on the next day's open (11:00).
    expect(
      nextBookableWallTime(
        new Date("2026-07-18T02:07:00.000Z"), // 2026-07-17 22:07 EDT
        30,
        30,
        "America/New_York",
        { openHHMM: "11:00", closeHHMM: "22:00" },
      ),
    ).toBe("2026-07-18T11:00");
  });

  it("snaps a pre-open candidate up to opening time", () => {
    // 08:00 EDT + 0 advance, open at 11:00 → 11:00 same day.
    expect(
      nextBookableWallTime(
        new Date("2026-07-18T12:00:00.000Z"), // 08:00 EDT
        0,
        30,
        "America/New_York",
        { openHHMM: "11:00", closeHHMM: "22:00" },
      ),
    ).toBe("2026-07-18T11:00");
  });

  it("keeps an in-window candidate after rounding", () => {
    expect(
      nextBookableWallTime(
        new Date("2026-07-18T18:07:00.000Z"), // 14:07 EDT
        30,
        30,
        "America/New_York",
        { openHHMM: "11:00", closeHHMM: "22:00" },
      ),
    ).toBe("2026-07-18T15:00");
  });


  // R2-11: L1-17 clamped the candidate with the next OPEN day's hours but left
  // it on TODAY's date, so on a closed day the backend rejected the seeded form
  // with outside_operating_window. The window must be resolved per candidate
  // day so a closed day rolls the DATE forward too.
  describe("per-day operating windows (R2-11)", () => {
    it("rolls to the next open day when today is closed", () => {
      const closedToday = (localDate: string) =>
        localDate === "2026-07-18"
          ? null
          : { openHHMM: "11:00", closeHHMM: "22:00" };
      expect(
        nextBookableWallTime(
          new Date("2026-07-18T18:07:00.000Z"), // Sat 14:07 EDT — inside 11-22
          30,
          30,
          "America/New_York",
          closedToday,
        ),
      ).toBe("2026-07-19T11:00");
    });

    it.each([
      ["before lunch", "2026-07-18T09:10:00.000Z", "2026-07-18T12:00"],
      ["after the last lunch start", "2026-07-18T14:10:00.000Z", "2026-07-18T19:00"],
      ["after the last dinner start", "2026-07-18T22:10:00.000Z", "2026-07-19T12:00"],
    ])("uses both services of a day: %s", (_name, now, want) => {
      expect(
        nextBookableWallTime(
          new Date(now),
          0,
          30,
          "UTC",
          () => [
            { openHHMM: "12:00", closeHHMM: "15:00" },
            { openHHMM: "19:00", closeHHMM: "23:00" },
          ],
          { serviceMinutes: 90 },
        ),
      ).toBe(want);
    });

    it("skips a run of closed days", () => {
      const openMondayOnly = (localDate: string) =>
        localDate === "2026-07-20"
          ? { openHHMM: "11:00", closeHHMM: "22:00" }
          : null;
      expect(
        nextBookableWallTime(
          new Date("2026-07-18T18:07:00.000Z"),
          30,
          30,
          "America/New_York",
          openMondayOnly,
        ),
      ).toBe("2026-07-20T11:00");
    });

    it("uses the candidate day's own hours, not today's", () => {
      const hours = (localDate: string) =>
        localDate === "2026-07-18"
          ? { openHHMM: "11:00", closeHHMM: "15:00" }
          : { openHHMM: "17:00", closeHHMM: "23:00" };
      expect(
        nextBookableWallTime(
          new Date("2026-07-18T18:40:00.000Z"), // 14:40 EDT → 15:30, past close
          30,
          30,
          "America/New_York",
          hours,
        ),
      ).toBe("2026-07-19T17:00");
    });

    it("still accepts a single static window for every day", () => {
      expect(
        nextBookableWallTime(
          new Date("2026-07-18T02:07:00.000Z"), // 2026-07-17 22:07 EDT
          30,
          30,
          "America/New_York",
          { openHHMM: "11:00", closeHHMM: "22:00" },
        ),
      ).toBe("2026-07-18T11:00");
    });
  });

  it("formats an instant for audit preview", () => {
    expect(
      instantToWallTime(
        new Date("2026-07-18T19:00:00.000Z"),
        "America/Argentina/Buenos_Aires",
      ),
    ).toBe("2026-07-18T16:00");
  });
});

describe("nextBookableWallTime serviceMinutes (L1-17)", () => {
  it("does not seed a start that cannot finish before close", () => {
    // Open 09:00–17:00, duration 120 + buffer 15 = 135 min → last start 14:45.
    // Candidate at 16:00 must roll to next open day rather than accept 16:00.
    const now = new Date("2026-06-01T15:00:00.000Z"); // 11:00 America/New_York EDT
    // Force candidate near close: minAdvance 0, interval 30, now just before close.
    // Use a TZ with fixed offset for determinism.
    const late = new Date("2026-06-01T20:30:00.000Z"); // 16:30 UTC
    const slot = nextBookableWallTime(
      late,
      0,
      30,
      "UTC",
      { openHHMM: "09:00", closeHHMM: "17:00" },
      { serviceMinutes: 120 + 15 },
    );
    // 16:30 cannot fit 135m before 17:00 → next day open
    expect(slot.startsWith("2026-06-02T09:")).toBe(true);
  });

  it("still accepts a start that fits duration+buffer before close", () => {
    const mid = new Date("2026-06-01T12:00:00.000Z"); // 12:00 UTC
    const slot = nextBookableWallTime(
      mid,
      0,
      30,
      "UTC",
      { openHHMM: "09:00", closeHHMM: "17:00" },
      { serviceMinutes: 120 + 15 },
    );
    expect(slot).toBe("2026-06-01T12:00");
  });
});

describe("hours that end at or past midnight", () => {
  const tz = "America/Argentina/Buenos_Aires";
  const first = (
    wall: string,
    open: string,
    close: string,
    serviceMinutes = 120,
  ) =>
    nextBookableWallTime(wallTimeToInstant(wall, tz), 30, 30, tz, () => ({
      openHHMM: open,
      closeHHMM: close,
    }), { serviceMinutes });

  it("prefills tonight, not two weeks ahead", () => {
    expect(first("2026-12-23T15:10", "18:00", "02:00")).toBe("2026-12-23T18:00");
    expect(first("2026-12-23T15:10", "12:00", "00:00")).toBe("2026-12-23T16:00");
    expect(first("2026-12-23T15:10", "00:00", "00:00")).toBe("2026-12-23T16:00");
    expect(first("2026-12-23T22:50", "12:00", "00:00")).toBe("2026-12-24T12:00");
  });

  it("offers the rest of last night's service after midnight", () => {
    expect(first("2026-12-24T00:10", "18:00", "03:00")).toBe("2026-12-24T01:00");
    expect(first("2026-12-24T01:10", "18:00", "03:00")).toBe("2026-12-24T18:00");
  });

  it("uses last night's hours when today is closed", () => {
    expect(
      nextBookableWallTime(
        wallTimeToInstant("2027-01-01T00:10", tz),
        0,
        30,
        tz,
        (date) =>
          date === "2027-01-01" ? null : { openHHMM: "18:00", closeHHMM: "03:00" },
        { serviceMinutes: 120 },
      ),
    ).toBe("2027-01-01T00:30");
  });
});

describe("wallTimeRange", () => {
  const tz = "America/New_York";
  const walls = (date: string, start: string, end: string) => {
    const range = wallTimeRange(date, start, end, tz);
    return [range.start, range.end].map((at) => instantToWallTime(at, tz));
  };

  it("ends an overnight window at its clock time when clocks change", () => {
    expect(walls("2027-03-13", "20:00", "04:00")).toEqual([
      "2027-03-13T20:00",
      "2027-03-14T04:00",
    ]);
    expect(walls("2026-10-31", "20:00", "04:00")).toEqual([
      "2026-10-31T20:00",
      "2026-11-01T04:00",
    ]);
  });

  it("moves an end that the clocks skip to right after the change", () => {
    expect(walls("2027-03-13", "20:00", "02:30")[1]).toBe("2027-03-14T03:30");
    expect(walls("2027-03-14", "20:00", "02:30")[1]).toBe("2027-03-15T02:30");
  });

  it("keeps a window within one date", () => {
    expect(walls("2026-12-31", "09:00", "17:30")).toEqual([
      "2026-12-31T09:00",
      "2026-12-31T17:30",
    ]);
  });
});
