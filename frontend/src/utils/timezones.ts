// Common timezones grouped by region for business settings
export interface TimezoneOption {
  value: string; // IANA timezone identifier
  label: string; // Display name
  offset: string; // UTC offset for reference
}

const COMMON_TIMEZONES: TimezoneOption[] = [
  // Middle East & Gulf
  { value: "Asia/Dubai", label: "Dubai / Abu Dhabi (GST)", offset: "UTC+4" },
  { value: "Asia/Riyadh", label: "Riyadh / Saudi Arabia (AST)", offset: "UTC+3" },
  { value: "Asia/Kuwait", label: "Kuwait", offset: "UTC+3" },
  { value: "Asia/Bahrain", label: "Bahrain", offset: "UTC+3" },
  { value: "Asia/Qatar", label: "Qatar", offset: "UTC+3" },
  { value: "Asia/Muscat", label: "Muscat / Oman", offset: "UTC+4" },
  
  // Europe
  { value: "Europe/London", label: "London (GMT/BST)", offset: "UTC+0/+1" },
  { value: "Europe/Paris", label: "Paris", offset: "UTC+1/+2" },
  { value: "Europe/Madrid", label: "Madrid", offset: "UTC+1/+2" },
  { value: "Europe/Amsterdam", label: "Amsterdam", offset: "UTC+1/+2" },
  { value: "Europe/Berlin", label: "Berlin", offset: "UTC+1/+2" },
  { value: "Europe/Rome", label: "Rome", offset: "UTC+1/+2" },
  { value: "Europe/Brussels", label: "Brussels", offset: "UTC+1/+2" },
  { value: "Europe/Vienna", label: "Vienna", offset: "UTC+1/+2" },
  { value: "Europe/Zurich", label: "Zurich", offset: "UTC+1/+2" },
  { value: "Europe/Copenhagen", label: "Copenhagen", offset: "UTC+1/+2" },
  { value: "Europe/Oslo", label: "Oslo", offset: "UTC+1/+2" },
  { value: "Europe/Stockholm", label: "Stockholm", offset: "UTC+1/+2" },
  { value: "Europe/Warsaw", label: "Warsaw", offset: "UTC+1/+2" },
  { value: "Europe/Dublin", label: "Dublin", offset: "UTC+0/+1" },
  { value: "Europe/Lisbon", label: "Lisbon", offset: "UTC+0/+1" },
  { value: "Europe/Athens", label: "Athens", offset: "UTC+2/+3" },
  { value: "Europe/Istanbul", label: "Istanbul", offset: "UTC+3" },
  { value: "Europe/Moscow", label: "Moscow", offset: "UTC+3" },
  
  // Americas
  { value: "America/New_York", label: "New York (EST/EDT)", offset: "UTC-5/-4" },
  { value: "America/Chicago", label: "Chicago (CST/CDT)", offset: "UTC-6/-5" },
  { value: "America/Denver", label: "Denver (MST/MDT)", offset: "UTC-7/-6" },
  { value: "America/Los_Angeles", label: "Los Angeles (PST/PDT)", offset: "UTC-8/-7" },
  { value: "America/Toronto", label: "Toronto", offset: "UTC-5/-4" },
  { value: "America/Mexico_City", label: "Mexico City", offset: "UTC-6/-5" },
  { value: "America/Sao_Paulo", label: "São Paulo", offset: "UTC-3" },
  { value: "America/Argentina/Buenos_Aires", label: "Buenos Aires", offset: "UTC-3" },
  { value: "America/Santiago", label: "Santiago", offset: "UTC-4/-3" },
  { value: "America/Bogota", label: "Bogotá", offset: "UTC-5" },
  { value: "America/Lima", label: "Lima", offset: "UTC-5" },
  { value: "America/Montevideo", label: "Montevideo", offset: "UTC-3" },
  { value: "America/Asuncion", label: "Asunción", offset: "UTC-3" },
  { value: "America/La_Paz", label: "La Paz", offset: "UTC-4" },
  { value: "America/Guayaquil", label: "Guayaquil / Quito", offset: "UTC-5" },
  { value: "America/Costa_Rica", label: "San José (Costa Rica)", offset: "UTC-6" },
  { value: "America/Panama", label: "Panama City", offset: "UTC-5" },
  { value: "America/Santo_Domingo", label: "Santo Domingo", offset: "UTC-4" },
  
  // Asia Pacific
  { value: "Asia/Singapore", label: "Singapore", offset: "UTC+8" },
  { value: "Asia/Hong_Kong", label: "Hong Kong", offset: "UTC+8" },
  { value: "Asia/Tokyo", label: "Tokyo", offset: "UTC+9" },
  { value: "Asia/Seoul", label: "Seoul", offset: "UTC+9" },
  { value: "Asia/Shanghai", label: "Shanghai / Beijing", offset: "UTC+8" },
  { value: "Asia/Bangkok", label: "Bangkok", offset: "UTC+7" },
  { value: "Asia/Kolkata", label: "Mumbai / Delhi (IST)", offset: "UTC+5:30" },
  { value: "Australia/Sydney", label: "Sydney", offset: "UTC+10/+11" },
  { value: "Australia/Melbourne", label: "Melbourne", offset: "UTC+10/+11" },
  { value: "Pacific/Auckland", label: "Auckland", offset: "UTC+12/+13" },
  
  // Africa
  { value: "Africa/Cairo", label: "Cairo", offset: "UTC+2" },
  { value: "Africa/Johannesburg", label: "Johannesburg", offset: "UTC+2" },
  { value: "Africa/Lagos", label: "Lagos", offset: "UTC+1" },
  { value: "Africa/Nairobi", label: "Nairobi", offset: "UTC+3" },
  
  // Other
  { value: "UTC", label: "UTC (Coordinated Universal Time)", offset: "UTC+0" },
];

// Former zone names, still reported by browsers and saved on older venues.
const RENAMED_ZONES: Record<string, string> = {
  "Africa/Asmera": "Africa/Asmara",
  "America/Buenos_Aires": "America/Argentina/Buenos_Aires",
  "America/Catamarca": "America/Argentina/Catamarca",
  "America/Coral_Harbour": "America/Atikokan",
  "America/Cordoba": "America/Argentina/Cordoba",
  "America/Godthab": "America/Nuuk",
  "America/Indianapolis": "America/Indiana/Indianapolis",
  "America/Jujuy": "America/Argentina/Jujuy",
  "America/Louisville": "America/Kentucky/Louisville",
  "America/Mendoza": "America/Argentina/Mendoza",
  "Asia/Calcutta": "Asia/Kolkata",
  "Asia/Katmandu": "Asia/Kathmandu",
  "Asia/Rangoon": "Asia/Yangon",
  "Asia/Saigon": "Asia/Ho_Chi_Minh",
  "Atlantic/Faeroe": "Atlantic/Faroe",
  "Europe/Kiev": "Europe/Kyiv",
  "Pacific/Enderbury": "Pacific/Kanton",
  "Pacific/Ponape": "Pacific/Pohnpei",
  "Pacific/Truk": "Pacific/Chuuk",
};

/** The current IANA name of a zone. */
export function currentZoneName(zone: string): string {
  return RENAMED_ZONES[zone] ?? zone;
}

function runtimeZones(): string[] {
  try {
    return Intl.supportedValuesOf("timeZone");
  } catch {
    return [];
  }
}

/** The common zones first, then every other zone this browser knows. */
export const TIMEZONE_OPTIONS: TimezoneOption[] = (() => {
  const seen = new Set(COMMON_TIMEZONES.map((tz) => tz.value));
  const others: TimezoneOption[] = [];
  for (const id of runtimeZones()) {
    const value = currentZoneName(id);
    if (!value.includes("/") || value.startsWith("Etc/") || seen.has(value)) {
      continue;
    }
    seen.add(value);
    others.push({ value, label: value, offset: "" });
  }
  others.sort((a, b) => a.value.localeCompare(b.value));
  return [...COMMON_TIMEZONES, ...others];
})();

/**
 * Options for a venue timezone picker. The saved zone is always one of them, so
 * the picker never looks empty for a venue that has a timezone. Pass the zone the
 * page loaded with, not the draft, or it vanishes once another one is picked.
 */
export function timezoneOptionsFor(saved?: string | null): TimezoneOption[] {
  const zone = (saved ?? "").trim();
  if (!zone || TIMEZONE_OPTIONS.some((tz) => tz.value === zone)) {
    return TIMEZONE_OPTIONS;
  }
  const current = currentZoneName(zone);
  if (current !== zone && TIMEZONE_OPTIONS.some((tz) => tz.value === current)) {
    return TIMEZONE_OPTIONS.map((tz) =>
      tz.value === current ? { ...tz, value: zone } : tz,
    );
  }
  return [...TIMEZONE_OPTIONS, { value: zone, label: zone, offset: "" }];
}

// Helper function to get timezone display name
export function getTimezoneLabel(timezone: string): string {
  const option = TIMEZONE_OPTIONS.find(tz => tz.value === timezone);
  return option ? option.label : timezone;
}

/** The label a person can read: the common name, else the zone's city. */
export function readableTimezone(timezone: string): string {
  const label = getTimezoneLabel(currentZoneName(timezone));
  return label.includes("/") && !label.includes(" ")
    ? timezoneCity(timezone)
    : label;
}

/** The city of a zone for running text: no region, no zone abbreviation. */
export function timezoneCity(timezone: string): string {
  const label = getTimezoneLabel(currentZoneName(timezone));
  return label
    .replace(/\s*\(.*\)$/, "")
    .replace(/^[\w-]+\/(?:.*\/)?/, "")
    .replace(/_/g, " ");
}
