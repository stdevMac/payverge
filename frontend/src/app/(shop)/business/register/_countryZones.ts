import { COUNTRY_OPTIONS } from "@/lib/geoDefaults";
import { currentZoneName } from "@/utils/timezones";

// Zones of a country besides its default one in geoDefaults (IANA zone.tab).
const OTHER_ZONES: Record<string, string> = {
  AR: [
    "America/Argentina/Cordoba America/Argentina/Salta",
    "America/Argentina/Jujuy America/Argentina/Tucuman",
    "America/Argentina/Catamarca America/Argentina/La_Rioja",
    "America/Argentina/San_Juan America/Argentina/Mendoza",
    "America/Argentina/San_Luis America/Argentina/Rio_Gallegos",
    "America/Argentina/Ushuaia",
  ].join(" "),
  AU: [
    "Australia/Lord_Howe Antarctica/Macquarie Australia/Hobart",
    "Australia/Melbourne Australia/Broken_Hill Australia/Brisbane",
    "Australia/Lindeman Australia/Adelaide Australia/Darwin Australia/Perth",
    "Australia/Eucla",
  ].join(" "),
  BR: [
    "America/Noronha America/Belem America/Fortaleza America/Recife",
    "America/Araguaina America/Maceio America/Bahia America/Campo_Grande",
    "America/Cuiaba America/Santarem America/Porto_Velho America/Boa_Vista",
    "America/Manaus America/Eirunepe America/Rio_Branco",
  ].join(" "),
  CA: [
    "America/St_Johns America/Halifax America/Glace_Bay America/Moncton",
    "America/Goose_Bay America/Blanc-Sablon America/Iqaluit",
    "America/Atikokan America/Winnipeg America/Resolute",
    "America/Rankin_Inlet America/Regina America/Swift_Current",
    "America/Edmonton America/Cambridge_Bay America/Inuvik",
    "America/Vancouver America/Creston America/Dawson_Creek",
    "America/Fort_Nelson America/Whitehorse America/Dawson",
  ].join(" "),
  CD: "Africa/Lubumbashi",
  CL: "America/Coyhaique America/Punta_Arenas Pacific/Easter",
  CN: "Asia/Urumqi",
  CY: "Asia/Famagusta",
  DE: "Europe/Busingen",
  EC: "Pacific/Galapagos",
  ES: "Africa/Ceuta Atlantic/Canary",
  FM: "Pacific/Chuuk Pacific/Kosrae",
  GL: "America/Danmarkshavn America/Scoresbysund America/Thule",
  ID: "Asia/Pontianak Asia/Makassar Asia/Jayapura",
  KI: "Pacific/Kanton Pacific/Kiritimati",
  KZ: [
    "Asia/Qyzylorda Asia/Qostanay Asia/Aqtobe Asia/Aqtau Asia/Atyrau",
    "Asia/Oral",
  ].join(" "),
  MH: "Pacific/Kwajalein",
  MN: "Asia/Hovd",
  MX: [
    "America/Cancun America/Merida America/Monterrey America/Matamoros",
    "America/Chihuahua America/Ciudad_Juarez America/Ojinaga",
    "America/Mazatlan America/Bahia_Banderas America/Hermosillo",
    "America/Tijuana",
  ].join(" "),
  MY: "Asia/Kuching",
  NZ: "Pacific/Chatham",
  PF: "Pacific/Marquesas Pacific/Gambier",
  PG: "Pacific/Bougainville",
  PS: "Asia/Gaza",
  PT: "Atlantic/Madeira Atlantic/Azores",
  RU: [
    "Europe/Kaliningrad Europe/Kirov Europe/Volgograd Europe/Astrakhan",
    "Europe/Saratov Europe/Ulyanovsk Europe/Samara Asia/Yekaterinburg",
    "Asia/Omsk Asia/Novosibirsk Asia/Barnaul Asia/Tomsk Asia/Novokuznetsk",
    "Asia/Krasnoyarsk Asia/Irkutsk Asia/Chita Asia/Yakutsk Asia/Khandyga",
    "Asia/Vladivostok Asia/Ust-Nera Asia/Magadan Asia/Sakhalin",
    "Asia/Srednekolymsk Asia/Kamchatka Asia/Anadyr",
  ].join(" "),
  UA: "Europe/Simferopol",
  US: [
    "America/Detroit America/Kentucky/Louisville",
    "America/Kentucky/Monticello America/Indiana/Indianapolis",
    "America/Indiana/Vincennes America/Indiana/Winamac",
    "America/Indiana/Marengo America/Indiana/Petersburg",
    "America/Indiana/Vevay America/Chicago America/Indiana/Tell_City",
    "America/Indiana/Knox America/Menominee America/North_Dakota/Center",
    "America/North_Dakota/New_Salem America/North_Dakota/Beulah",
    "America/Denver America/Boise America/Phoenix America/Los_Angeles",
    "America/Anchorage America/Juneau America/Sitka America/Metlakatla",
    "America/Yakutat America/Nome America/Adak Pacific/Honolulu",
  ].join(" "),
  UZ: "Asia/Samarkand",
};

// Uninhabited islands that borrow a zone from their neighbour.
const NOT_A_GUESS = new Set(["BV", "HM"]);

const COUNTRY_BY_ZONE: Map<string, string> = (() => {
  const byZone = new Map<string, string>();
  for (const { code, timezone } of COUNTRY_OPTIONS) {
    if (!NOT_A_GUESS.has(code)) byZone.set(timezone, code);
  }
  for (const [code, zones] of Object.entries(OTHER_ZONES)) {
    for (const zone of zones.split(" ")) byZone.set(zone, code);
  }
  return byZone;
})();

/** The country a time zone belongs to, or "" for UTC and unknown zones. */
export function countryOfZone(zone: string): string {
  return COUNTRY_BY_ZONE.get(currentZoneName(zone)) ?? "";
}
