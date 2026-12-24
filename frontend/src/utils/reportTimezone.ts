/**
 * Resolve the default timezone for daily/weekly email report plugins.
 * Preference order: saved config → business profile timezone → UTC.
 */
export function resolveReportTimezone(
  configTimezone: string | null | undefined,
  businessTimezone: string | null | undefined,
): string {
  const config = (configTimezone ?? "").trim();
  if (config) return config;
  const business = (businessTimezone ?? "").trim();
  if (business) return business;
  return "UTC";
}

/** A saved whole number from 0 to max, else the default. 0 is a valid choice. */
export function intSetting(value: unknown, max: number, fallback: number): number {
  const n = typeof value === "string" ? Number(value || NaN) : value;
  return typeof n === "number" && Number.isInteger(n) && n >= 0 && n <= max
    ? n
    : fallback;
}
