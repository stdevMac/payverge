/**
 * N-4: Reservaciones header must print a human timezone label, not raw IANA
 * (e.g. "New York (EST/EDT)" instead of "America/New_York").
 */
import fs from "fs";
import path from "path";
import { getTimezoneLabel, readableTimezone } from "@/utils/timezones";

const SRC = path.resolve(
  __dirname,
  "../ReservationManager.tsx",
);

describe("ReservationManager timezone header (N-4)", () => {
  it("wires readableTimezone into the timesShownInTimezone caveat", () => {
    const src = fs.readFileSync(SRC, "utf8");
    expect(src).toMatch(/readableTimezone/);
    expect(src).toMatch(/timesShownInTimezone/);
    // Must not pass the raw IANA id as the {tz} replacement alone.
    expect(src).toMatch(
      /timesShownInTimezone[\s\S]{0,200}readableTimezone\(businessTimezone\)/,
    );
  });

  it.each([
    ["America/New_York", "New York (EST/EDT)"],
    ["America/Guatemala", "Guatemala"],
    ["America/Argentina/Cordoba", "Cordoba"],
    ["America/Port-au-Prince", "Port-au-Prince"],
  ])("reads %s as %s", (zone, label) => {
    expect(readableTimezone(zone)).toBe(label);
  });

  it("maps America/New_York to a human label", () => {
    expect(getTimezoneLabel("America/New_York")).toBe("New York (EST/EDT)");
    expect(getTimezoneLabel("America/New_York")).not.toBe("America/New_York");
  });
});
