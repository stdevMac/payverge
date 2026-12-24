/** @jest-environment jsdom */
import { countryOfZone } from "../_countryZones";
import { currencyLabel, guessCountry, venueTimeZone } from "../_placeGuess";

function device(timeZone: string, languages: string[] = ["en-US"]) {
  jest
    .spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions")
    .mockReturnValue({ timeZone } as Intl.ResolvedDateTimeFormatOptions);
  jest.spyOn(window.navigator, "languages", "get").mockReturnValue(languages);
}
afterEach(() => jest.restoreAllMocks());

describe("guessCountry", () => {
  it.each([
    ["America/Los_Angeles", "US"],
    ["America/Phoenix", "US"],
    ["America/Tijuana", "MX"],
    ["America/Argentina/Cordoba", "AR"],
    ["America/Buenos_Aires", "AR"],
    ["America/Guatemala", "GT"],
    ["Asia/Calcutta", "IN"],
    ["Europe/Oslo", "NO"],
    ["Atlantic/Canary", "ES"],
  ])("reads the device time zone %s as %s", (zone, country) => {
    device(zone, ["en-US"]);
    expect(guessCountry("en")).toBe(country);
  });

  it("then the region of the browser's languages", () => {
    device("UTC", ["es-419", "es-GT"]);
    expect(guessCountry("en")).toBe("GT");
  });

  it("then the page language", () => {
    device("Etc/Unknown", ["es"]);
    expect(guessCountry("es-AR")).toBe("AR");
    expect(guessCountry("es")).toBe("");
  });
});

describe("venueTimeZone", () => {
  it("uses the device's zone only inside the chosen country", () => {
    device("America/Los_Angeles");
    expect(venueTimeZone("US")).toBe("America/Los_Angeles");
    expect(venueTimeZone("AR")).toBe("America/Argentina/Buenos_Aires");
    device("America/Tijuana");
    expect(venueTimeZone("US")).toBe("America/New_York");
  });

  it("sends the current name of a renamed zone", () => {
    device("Asia/Calcutta");
    expect(venueTimeZone("IN")).toBe("Asia/Kolkata");
  });
});

it("has no country for UTC", () => {
  expect(countryOfZone("UTC")).toBe("");
});

it("names a currency in the page's language", () => {
  expect(currencyLabel("GTQ", "en")).toBe("Guatemalan quetzals (GTQ)");
  expect(currencyLabel("USD", "es")).toBe("dólares estadounidenses (USD)");
});
