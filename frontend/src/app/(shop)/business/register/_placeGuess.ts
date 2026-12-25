import {
  defaultRegisterCountryForLocale,
  getDefaultsForCountry,
} from "@/lib/geoDefaults";
import { ISO_3166_ALPHA2_CODES } from "@/lib/isoCountries";
import { currentZoneName } from "@/utils/timezones";
import { countryOfZone } from "./_countryZones";

function deviceTimeZone(): string {
  try {
    return currentZoneName(
      Intl.DateTimeFormat().resolvedOptions().timeZone || "",
    );
  } catch {
    return "";
  }
}

function browserRegion(): string {
  if (typeof navigator === "undefined") return "";
  for (const tag of navigator.languages ?? []) {
    try {
      const region = new Intl.Locale(tag).region ?? "";
      if (ISO_3166_ALPHA2_CODES.includes(region)) {
        return region;
      }
    } catch {
      // Not a valid language tag.
    }
  }
  return "";
}

/**
 * Where the restaurant probably is: the device's time zone says more than its
 * language ("en-US" is common everywhere), and the page language comes last.
 */
export function guessCountry(locale: string): string {
  return (
    countryOfZone(deviceTimeZone()) ||
    browserRegion() ||
    defaultRegisterCountryForLocale(locale)
  );
}

/** The device's zone when it is in the venue's country, else the country's default. */
export function venueTimeZone(country: string): string {
  const zone = deviceTimeZone();
  return zone && countryOfZone(zone) === country
    ? zone
    : getDefaultsForCountry(country).timezone;
}

/** "Argentine pesos (ARS)" in the page's language. */
export function currencyLabel(code: string, locale: string): string {
  try {
    const name = new Intl.NumberFormat(locale, {
      style: "currency",
      currency: code,
      currencyDisplay: "name",
    })
      .formatToParts(2)
      .find((part) => part.type === "currency")?.value;
    return name && name !== code ? `${name} (${code})` : code;
  } catch {
    return code;
  }
}
