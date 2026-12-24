/** @jest-environment jsdom */
import { render, screen, within } from "@testing-library/react";
import type { PublicBusiness } from "@/api/publicBusiness";
import BusinessContactTab from "../BusinessContactTab";
import BusinessFooter from "../BusinessFooter";
import { parseBusinessDateDow, withTodaysException } from "../storefrontHours";

const week = [0, 1, 2, 3, 4, 5, 6].map((day) => ({
  day_of_week: day,
  open_time: "09:00",
  close_time: "17:00",
  is_closed: false,
}));
// A Friday with a split shift.
const FRIDAY = "2026-12-25";
const hours = [
  ...week,
  { day_of_week: 5, open_time: "19:00", close_time: "23:00", is_closed: false },
];

describe("withTodaysException", () => {
  it("replaces every period of today with a closure and keeps the other days", () => {
    const listed = withTodaysException(
      hours,
      [{ exception_date: FRIDAY, is_closed: true, open_time: null, close_time: null }],
      FRIDAY,
    );
    expect(listed.filter((row) => row.day_of_week === 5)).toEqual([
      expect.objectContaining({ is_closed: true }),
    ]);
    expect(listed.filter((row) => row.day_of_week !== 5)).toHaveLength(6);
  });

  it("lists special hours today", () => {
    expect(
      withTodaysException(
        hours,
        [{ exception_date: FRIDAY, is_closed: false, open_time: "12:00", close_time: "15:00" }],
        FRIDAY,
      ).filter((row) => row.day_of_week === 5),
    ).toEqual([
      expect.objectContaining({ open_time: "12:00", close_time: "15:00", is_closed: false }),
    ]);
  });

  it("leaves the hours alone on other dates and when the venue lists none", () => {
    const closed = [{ exception_date: FRIDAY, is_closed: true }];
    expect(withTodaysException(hours, closed, "2026-12-18")).toBe(hours);
    expect(withTodaysException([], closed, FRIDAY)).toEqual([]);
  });
});

describe("today in the hour lists", () => {
  const business = {
    id: 1,
    name: "Bistro",
    social_media: "{}",
    show_operating_hours: true,
  } as unknown as PublicBusiness;
  const t = (key: string) => key;

  beforeEach(() => {
    // Already Tuesday for the visitor, still Monday at the venue.
    jest.useFakeTimers().setSystemTime(new Date(2026, 11, 22, 3));
  });
  afterEach(() => jest.useRealTimers());

  it.each([
    ["Contact tab", BusinessContactTab],
    ["footer", BusinessFooter],
  ])("the %s marks the venue's day, not the visitor's", (_name, Component) => {
    render(
      <Component
        business={business}
        designSettings={{ primary_color: "#1a6b6a", secondary_color: "#1a6b6a" }}
        operatingHours={week}
        businessDate="2026-12-21"
        t={t}
      />,
    );
    const today = screen.getByText(/businessPage\.today/).closest("li")!;
    expect(within(today).getByText(/businessPage\.days\.monday/)).toBeInTheDocument();
  });

  it("parses only real date keys", () => {
    expect(parseBusinessDateDow(FRIDAY)).toBe(5);
    expect(parseBusinessDateDow("today")).toBeNull();
    expect(parseBusinessDateDow(undefined)).toBeNull();
  });
});
