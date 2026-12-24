import { COUNTRY_OPTIONS } from "@/lib/geoDefaults";
import {
  getTimezoneLabel,
  TIMEZONE_OPTIONS,
  timezoneOptionsFor,
} from "./timezones";

const values = (saved?: string | null) =>
  timezoneOptionsFor(saved).map((tz) => tz.value);

describe("venue timezone options", () => {
  it("list the zone that every registration country sets", () => {
    const listed = TIMEZONE_OPTIONS.map((tz) => tz.value);
    const missing = COUNTRY_OPTIONS.filter((c) => !listed.includes(c.timezone));
    expect(missing).toEqual([]);
  });

  it("are unique by value and label", () => {
    const labels = TIMEZONE_OPTIONS.map((tz) => tz.label);
    expect(new Set(labels).size).toBe(labels.length);
    expect(new Set(values()).size).toBe(values().length);
  });

  it("keep a saved zone that is not listed", () => {
    expect(values("Pacific/Easter")).toContain("Pacific/Easter");
    expect(values("Europe/Berlin")).toHaveLength(TIMEZONE_OPTIONS.length);
  });

  it("show a venue saved under the old Buenos Aires name once", () => {
    const options = timezoneOptionsFor("America/Buenos_Aires");
    const matches = options.filter((tz) => tz.label === "Buenos Aires");
    expect(matches.map((tz) => tz.value)).toEqual(["America/Buenos_Aires"]);
    expect(getTimezoneLabel("America/Argentina/Buenos_Aires")).toBe(
      "Buenos Aires",
    );
  });
});
