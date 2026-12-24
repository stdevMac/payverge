// Full ISO-3166-1 alpha-2 registry for the registration country picker.
// Every code has a currency and time zone in frontend/src/lib/geoDefaults.ts
// and its mirror, backend/internal/geodefaults.
// Display names come from Intl.DisplayNames so they localize for free.

export const ISO_3166_ALPHA2_CODES: readonly string[] = [
  "AD","AE","AF","AG","AI","AL","AM","AO","AQ","AR","AS","AT","AU","AW","AX","AZ",
  "BA","BB","BD","BE","BF","BG","BH","BI","BJ","BL","BM","BN","BO","BQ","BR","BS","BT","BV","BW","BY","BZ",
  "CA","CC","CD","CF","CG","CH","CI","CK","CL","CM","CN","CO","CR","CU","CV","CW","CX","CY","CZ",
  "DE","DJ","DK","DM","DO","DZ",
  "EC","EE","EG","EH","ER","ES","ET",
  "FI","FJ","FK","FM","FO","FR",
  "GA","GB","GD","GE","GF","GG","GH","GI","GL","GM","GN","GP","GQ","GR","GS","GT","GU","GW","GY",
  "HK","HM","HN","HR","HT","HU",
  "ID","IE","IL","IM","IN","IO","IQ","IR","IS","IT",
  "JE","JM","JO","JP",
  "KE","KG","KH","KI","KM","KN","KP","KR","KW","KY","KZ",
  "LA","LB","LC","LI","LK","LR","LS","LT","LU","LV","LY",
  "MA","MC","MD","ME","MF","MG","MH","MK","ML","MM","MN","MO","MP","MQ","MR","MS","MT","MU","MV","MW","MX","MY","MZ",
  "NA","NC","NE","NF","NG","NI","NL","NO","NP","NR","NU","NZ",
  "OM",
  "PA","PE","PF","PG","PH","PK","PL","PM","PN","PR","PS","PT","PW","PY",
  "QA",
  "RE","RO","RS","RU","RW",
  "SA","SB","SC","SD","SE","SG","SH","SI","SJ","SK","SL","SM","SN","SO","SR","SS","ST","SV","SX","SY","SZ",
  "TC","TD","TF","TG","TH","TJ","TK","TL","TM","TN","TO","TR","TT","TV","TW","TZ",
  "UA","UG","UM","US","UY","UZ",
  "VA","VC","VE","VG","VI","VN","VU",
  "WF","WS",
  "YE","YT",
  "ZA","ZM","ZW",
];

export interface IsoCountryOption {
  code: string;
  name: string;
}

/**
 * Returns every ISO country as {code, name}, localized to `locale` when the
 * runtime's ICU data supports it (falls back to English, then the raw code),
 * sorted by localized display name.
 */
export function getAllCountryOptions(locale: string = "en"): IsoCountryOption[] {
  let display: Intl.DisplayNames | null = null;
  try {
    display = new Intl.DisplayNames([locale, "en"], { type: "region" });
  } catch {
    display = null;
  }
  return ISO_3166_ALPHA2_CODES.map((code) => ({
    code,
    name: display?.of(code) ?? code,
  })).sort((a, b) => a.name.localeCompare(b.name, locale));
}

const plain = (text: string) =>
  text.normalize("NFD").replace(/\p{M}/gu, "").trim().toLowerCase();

/** Names people type that the official display name does not contain. */
const COUNTRY_ALIASES: Record<string, readonly string[]> = {
  AE: ["uae", "eau"],
  GB: ["uk", "england", "scotland", "wales", "inglaterra", "escocia", "gales"],
  NL: ["holland", "holanda"],
  US: ["usa", "america", "eeuu", "ee.uu."],
};

/** Whether a country belongs in the list while someone types `typed`. */
export function countryMatches(
  { name, code }: IsoCountryOption,
  typed: string,
): boolean {
  const query = plain(typed);
  if (!query || plain(name).includes(query)) return true;
  if (query.length < 2) return false;
  return (
    code.toLowerCase() === query ||
    (COUNTRY_ALIASES[code] ?? []).some((alias) => alias.startsWith(query))
  );
}

let codeByName: Map<string, string> | null = null;

/**
 * The ISO code for a saved country: the code itself, or its English or Spanish
 * name, as older venues typed it. Null for anything else.
 */
export function countryCodeFor(saved: string): string | null {
  const code = saved.trim().toUpperCase();
  if (ISO_3166_ALPHA2_CODES.includes(code)) return code;
  codeByName ??= new Map(
    ["es", "en"].flatMap((locale) =>
      getAllCountryOptions(locale).map((c) => [plain(c.name), c.code] as const),
    ),
  );
  return codeByName.get(plain(saved)) ?? null;
}

/** A saved country to show: a code by its name, anything else as written. */
export function countryDisplayName(
  saved: string | null | undefined,
  locale: string = "en",
): string {
  const text = (saved ?? "").trim();
  if (!ISO_3166_ALPHA2_CODES.includes(text)) return text;
  try {
    return new Intl.DisplayNames([locale, "en"], { type: "region" }).of(text) ?? text;
  } catch {
    return text;
  }
}
