import { COUNTRY_OPTIONS } from "@/lib/geoDefaults";
import {
  currentZoneName,
  getTimezoneLabel,
  TIMEZONE_OPTIONS,
  timezoneCity,
  timezoneOptionsFor,
  ZONE_SEARCH_WORDS,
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

  it.each([
    "America/Guatemala",
    "America/El_Salvador",
    "America/Tegucigalpa",
    "America/Managua",
    "America/Caracas",
    "America/Puerto_Rico",
    "America/Tijuana",
  ])("offer %s", (zone) => {
    expect(values()).toContain(zone);
  });

  it("list a renamed zone once, under its current name", () => {
    expect(currentZoneName("Asia/Calcutta")).toBe("Asia/Kolkata");
    expect(values()).toContain("Asia/Kolkata");
    expect(values()).not.toContain("Asia/Calcutta");
  });

  it("give a plain city name for a sentence", () => {
    expect(timezoneCity("America/New_York")).toBe("New York");
    expect(timezoneCity("America/Buenos_Aires")).toBe("Buenos Aires");
    expect(timezoneCity("Asia/Dubai")).toBe("Dubai / Abu Dhabi");
    expect(timezoneCity("America/El_Salvador")).toBe("El Salvador");
    expect(timezoneCity("America/Argentina/Rio_Gallegos")).toBe("Rio Gallegos");
  });
});

describe("Spanish search words", () => {
  it("name only zones that exist", () => {
    for (const zone of Object.keys(ZONE_SEARCH_WORDS)) {
      expect(() => new Intl.DateTimeFormat("en", { timeZone: zone })).not.toThrow();
    }
    expect(ZONE_SEARCH_WORDS["Asia/Tokyo"]).toContain("Tokio");
  });
});
