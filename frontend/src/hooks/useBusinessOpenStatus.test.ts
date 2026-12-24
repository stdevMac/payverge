import { getBusinessOpenStatus } from "@/hooks/useBusinessOpenStatus";

describe("getBusinessOpenStatus", () => {
  it("uses the business timezone instead of the browser timezone", () => {
    const status = getBusinessOpenStatus(
      [
        {
          day_of_week: 6,
          open_time: "12:00",
          close_time: "22:00",
          is_closed: false,
        },
      ],
      "Asia/Dubai",
      new Date("2026-03-07T10:00:00.000Z"),
    );

    expect(status.isOpen).toBe(true);
    expect(status.businessDate).toBe("2026-03-07");
    expect(status.businessTime).toBe("14:00");
  });

  it("keeps overnight hours open after midnight from the previous day", () => {
    const status = getBusinessOpenStatus(
      [
        {
          day_of_week: 5,
          open_time: "18:00",
          close_time: "02:00",
          is_closed: false,
        },
        {
          day_of_week: 6,
          open_time: "00:00",
          close_time: "00:00",
          is_closed: true,
        },
      ],
      "UTC",
      new Date("2026-03-07T01:00:00.000Z"),
    );

    expect(status.isOpen).toBe(true);
    expect(status.businessTime).toBe("01:00");
  });

  it("counts the first hour after midnight as the new day", () => {
    const overnight = [
      { day_of_week: 5, open_time: "18:00", close_time: "02:00", is_closed: false },
    ];
    const status = getBusinessOpenStatus(
      overnight,
      "UTC",
      new Date("2026-03-07T00:30:00.000Z"),
    );
    expect(status.isOpen).toBe(true);
    expect(status.businessTime).toBe("00:30");
  });

  it("reads hours in UTC when the timezone is unknown", () => {
    expect(
      getBusinessOpenStatus([], "Not/AZone", new Date("2026-03-07T10:00:00.000Z"))
        .businessTime,
    ).toBe("10:00");
  });

  it("treats split-shift lunch/dinner as open only inside a period", () => {
    const hours = [
      {
        day_of_week: 1,
        open_time: "11:00",
        close_time: "15:00",
        is_closed: false,
      },
      {
        day_of_week: 1,
        open_time: "19:00",
        close_time: "23:00",
        is_closed: false,
      },
    ];
    // Monday 2026-03-09 13:00 UTC = open (lunch)
    expect(
      getBusinessOpenStatus(hours, "UTC", new Date("2026-03-09T13:00:00.000Z"))
        .isOpen,
    ).toBe(true);
    // Monday 16:00 UTC = closed (between shifts)
    expect(
      getBusinessOpenStatus(hours, "UTC", new Date("2026-03-09T16:00:00.000Z"))
        .isOpen,
    ).toBe(false);
    // Monday 20:00 UTC = open (dinner)
    expect(
      getBusinessOpenStatus(hours, "UTC", new Date("2026-03-09T20:00:00.000Z"))
        .isOpen,
    ).toBe(true);
  });

  it("uses kitchen close for OPEN NOW even when the door stays open later", () => {
    const hours = [
      {
        day_of_week: 2,
        open_time: "11:00",
        close_time: "23:00",
        kitchen_close_time: "22:00",
        is_closed: false,
      },
    ];
    // Tuesday 2026-03-10 21:30 UTC — kitchen still open
    expect(
      getBusinessOpenStatus(hours, "UTC", new Date("2026-03-10T21:30:00.000Z"))
        .isOpen,
    ).toBe(true);
    // 22:30 UTC — door open until 23:00 but kitchen closed → not "OPEN NOW"
    expect(
      getBusinessOpenStatus(hours, "UTC", new Date("2026-03-10T22:30:00.000Z"))
        .isOpen,
    ).toBe(false);
  });

  it("honors a holiday closed exception over the weekly grid", () => {
    const hours = [
      {
        day_of_week: 3,
        open_time: "11:00",
        close_time: "23:00",
        is_closed: false,
      },
    ];
    expect(
      getBusinessOpenStatus(
        hours,
        "UTC",
        new Date("2026-03-11T15:00:00.000Z"),
        [{ exception_date: "2026-03-11", is_closed: true }],
      ).isOpen,
    ).toBe(false);
  });

  describe("after midnight around special dates", () => {
    const tz = "America/Argentina/Buenos_Aires";
    const week = (open_time: string, close_time: string) =>
      [0, 1, 2, 3, 4, 5, 6].map((day_of_week) => ({
        day_of_week,
        open_time,
        close_time,
        is_closed: false,
      }));
    const openAt = (
      iso: string,
      hours: ReturnType<typeof week>,
      exceptions: Parameters<typeof getBusinessOpenStatus>[3] = [],
    ) => getBusinessOpenStatus(hours, tz, new Date(iso), exceptions).isOpen;
    const closed = (exception_date: string) => ({
      exception_date,
      is_closed: true,
    });
    const specialNight = {
      exception_date: "2026-12-31",
      open_time: "18:00",
      close_time: "03:00",
      is_closed: false,
    };

    it("runs New Year's Eve to its end although 1 January is closed", () => {
      const dates = [specialNight, closed("2027-01-01")];
      const hours = week("12:00", "23:00");
      expect(openAt("2027-01-01T03:30:00Z", hours, dates)).toBe(true); // 00:30
      expect(openAt("2027-01-01T05:59:00Z", hours, dates)).toBe(true); // 02:59
      expect(openAt("2027-01-01T06:01:00Z", hours, dates)).toBe(false); // 03:01
      expect(openAt("2027-01-01T16:00:00Z", hours, dates)).toBe(false); // 13:00
    });

    it("has no late service after a date marked closed", () => {
      expect(
        openAt("2027-01-01T04:00:00Z", week("18:00", "02:00"), [
          closed("2026-12-31"),
        ]),
      ).toBe(false);
    });

    it("does not read tonight's late hours back into this morning", () => {
      const hours = week("12:00", "23:00").map((row) =>
        row.day_of_week === 0
          ? { ...row, open_time: "20:00", close_time: "02:00" }
          : row,
      );
      expect(openAt("2027-01-03T03:30:00Z", hours)).toBe(false); // Sunday 00:30
      expect(openAt("2027-01-04T03:30:00Z", hours)).toBe(true); // Monday 00:30
    });

    it("keeps equal times open all day", () => {
      expect(openAt("2027-01-03T03:30:00Z", week("00:00", "00:00"))).toBe(true);
      expect(openAt("2027-01-03T11:00:00Z", week("09:00", "09:00"))).toBe(true);
    });
  });
});
