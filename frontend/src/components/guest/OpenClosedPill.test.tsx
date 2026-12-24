/** @jest-environment jsdom */
import React from "react";
import { render, screen } from "@testing-library/react";

import OpenClosedPill from "./OpenClosedPill";

// Identity-ish guest t() that interpolates {time} so we can assert the
// rendered time string.
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    currentLanguage: "en",
    t: (key: string, params?: Record<string, string | number>) => {
      if (key === "landing.statusClosedToday") return "Closed today";
      if (key === "landing.statusOpenUntil")
        return `Open until ${params?.time ?? ""}`;
      if (key === "landing.statusOpensAt")
        return `Opens at ${params?.time ?? ""}`;
      return key;
    },
  }),
}));

const SUNDAY = 0;
const MONDAY = 1;

describe("OpenClosedPill", () => {
  it("renders nothing when there are no hours", () => {
    const { container } = render(<OpenClosedPill hours={[]} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("shows 'Closed today' when today is marked closed", () => {
    // 2024-06-03 is a Monday.
    const now = new Date("2024-06-03T12:00:00Z");
    render(
      <OpenClosedPill
        hours={[{ day_of_week: MONDAY, open_time: "09:00", close_time: "17:00", is_closed: true }]}
        timezone="UTC"
        now={now}
      />,
    );
    expect(screen.getByText("Closed today")).toBeInTheDocument();
  });

  it("shows 'Open until' with a localized closing time during normal hours", () => {
    const now = new Date("2024-06-03T12:00:00Z"); // Monday 12:00 UTC
    render(
      <OpenClosedPill
        hours={[{ day_of_week: MONDAY, open_time: "09:00", close_time: "17:00" }]}
        timezone="UTC"
        now={now}
      />,
    );
    // Locale-formatted (12h) close time, not raw "17:00".
    expect(screen.getByText(/Open until/)).toBeInTheDocument();
    expect(screen.getByText(/5:00\s?PM/i)).toBeInTheDocument();
    expect(screen.queryByText(/17:00/)).not.toBeInTheDocument();
  });

  it("shows 'Opens at' before opening time", () => {
    const now = new Date("2024-06-03T07:00:00Z"); // Monday 07:00 UTC, before 09:00
    render(
      <OpenClosedPill
        hours={[{ day_of_week: MONDAY, open_time: "09:00", close_time: "17:00" }]}
        timezone="UTC"
        now={now}
      />,
    );
    expect(screen.getByText(/Opens at/)).toBeInTheDocument();
    expect(screen.getByText(/9:00\s?AM/i)).toBeInTheDocument();
  });

  it("is OPEN in the evening for an overnight venue (18:00 -> 02:00)", () => {
    const now = new Date("2024-06-03T20:00:00Z"); // Monday 20:00 UTC
    render(
      <OpenClosedPill
        hours={[{ day_of_week: MONDAY, open_time: "18:00", close_time: "02:00" }]}
        timezone="UTC"
        now={now}
      />,
    );
    // Bug repro: naive logic showed "Opens at 18:00" all evening. Correct
    // logic treats the venue as open.
    expect(screen.getByText(/Open until/)).toBeInTheDocument();
  });

  it("is OPEN after midnight from the previous day's overnight window", () => {
    // 2024-06-03 00:30 UTC is a Monday; the previous day (Sunday) closes at
    // 02:00, so the venue is still open. 00:30 also exercises the midnight-hour
    // normalization (ICU can report hour "24" at midnight).
    const now = new Date("2024-06-03T00:30:00Z");
    render(
      <OpenClosedPill
        hours={[{ day_of_week: SUNDAY, open_time: "18:00", close_time: "02:00" }]}
        timezone="UTC"
        now={now}
      />,
    );
    expect(screen.getByText(/Open until/)).toBeInTheDocument();
  });

  it("uses business timezone, not device clock, so guests abroad see honest closed state", () => {
    // 2024-06-03 15:00 UTC = 11:00 America/New_York (EDT, UTC-4) = open at 11:00
    // but also = 19:00 Asia/Dubai. Without timezone, a diner in Dubai at a
    // later wall-clock could disagree with venue closed banner. Pin now to
    // 07:00 UTC = 03:00 America/New_York (closed) while 07:00 is already
    // morning-ish globally — venue hours 11:00–23:00 NY → Opens at 11:00 AM.
    const now = new Date("2024-06-03T07:00:00Z");
    render(
      <OpenClosedPill
        hours={[
          {
            day_of_week: MONDAY,
            open_time: "11:00",
            close_time: "23:00",
            is_closed: false,
          },
        ]}
        timezone="America/New_York"
        now={now}
      />,
    );
    expect(screen.getByText(/Opens at/)).toBeInTheDocument();
    expect(screen.queryByText(/Open until/)).not.toBeInTheDocument();
  });

  it("shows Open until in business TZ during venue daytime", () => {
    // 16:00 UTC = 12:00 America/New_York → inside 11:00–23:00
    const now = new Date("2024-06-03T16:00:00Z");
    render(
      <OpenClosedPill
        hours={[
          {
            day_of_week: MONDAY,
            open_time: "11:00",
            close_time: "23:00",
            is_closed: false,
          },
        ]}
        timezone="America/New_York"
        now={now}
      />,
    );
    expect(screen.getByText(/Open until/)).toBeInTheDocument();
    expect(screen.getByText(/11:00\s?PM/i)).toBeInTheDocument();
  });

  describe("agrees with guest ordering", () => {
    // Thursday 31 December 2026 to Friday 1 January 2027, in Buenos Aires (UTC-3).
    const timezone = "America/Argentina/Buenos_Aires";
    const everyDay = (periods: [string, string][]) =>
      [0, 1, 2, 3, 4, 5, 6].flatMap((day_of_week) =>
        periods.map(([open_time, close_time]) => ({ day_of_week, open_time, close_time })),
      );
    const pill = (
      wall: string,
      periods: [string, string][],
      exceptions?: React.ComponentProps<typeof OpenClosedPill>["exceptions"],
    ) => {
      render(
        <OpenClosedPill
          hours={everyDay(periods)}
          exceptions={exceptions}
          timezone={timezone}
          now={new Date(`${wall}:00-03:00`)}
        />,
      );
      return screen.getByTestId("landing-open-pill").textContent?.replace(/\s/g, " ");
    };
    const newYear = [{ exception_date: "2027-01-01", is_closed: true }];

    it.each([
      ["is closed on a date marked closed", "2027-01-01T13:00", "Closed today"],
      ["stays open until last night's service ends", "2027-01-01T00:30", "Open until 2:00 AM"],
      ["is closed once last night's service ended", "2027-01-01T02:00", "Closed today"],
      ["is open the evening before", "2026-12-31T20:00", "Open until 2:00 AM"],
    ])("%s", (_name, wall, want) => {
      expect(pill(wall, [["12:00", "02:00"]], newYear)).toBe(want);
    });

    it("follows longer hours of a special date", () => {
      const longer = [
        { exception_date: "2026-12-31", open_time: "09:00", close_time: "23:30", is_closed: false },
      ];
      expect(pill("2026-12-31T23:00", [["12:00", "22:00"]], longer)).toBe("Open until 11:30 PM");
    });

    it.each([
      ["2026-12-31T13:00", "Open until 3:00 PM"],
      ["2026-12-31T16:00", "Opens at 7:00 PM"],
      ["2026-12-31T20:00", "Open until 11:00 PM"],
    ])("knows both periods of the day at %s", (wall, want) => {
      expect(pill(wall, [["12:00", "15:00"], ["19:00", "23:00"]])).toBe(want);
    });

    it("does not read tonight's service back into this morning", () => {
      const closedEve = [{ exception_date: "2026-12-31", is_closed: true }];
      expect(pill("2027-01-01T00:30", [["18:00", "02:00"]], closedEve)).toBe("Opens at 6:00 PM");
    });

    it("names the end of a 24-hour day that runs into a closed date", () => {
      expect(pill("2027-01-01T05:00", [["09:00", "09:00"]], newYear)).toBe("Open until 9:00 AM");
    });
  });
});
