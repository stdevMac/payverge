import { getTranslation } from "@/i18n/getTranslation";
import type { Locale } from "@/i18n/config";
import { countKey } from "@/i18n/countForm";
import { allergenDisplayName } from "@/utils/allergenLabel";

export interface KitchenNoteLabels {
  additionalItems: string;
  initialOrder: string;
  table: string;
  counter: string;
}

/**
 * Guest checkout persists English chrome ("Table 1 - Additional Items").
 * Remap the known suffix, and — inside those chrome notes only — the English
 * `<Table|Counter> <digits>` seed prefix (demo/default table names). Renamed
 * tables ("Patio A"), Chopper notes, and freeform text keep their stored
 * identity untouched (#776).
 */
const GUEST_NOTE_CHROME = [
  { suffix: "Additional Items", kind: "additionalItems" as const },
  { suffix: "Initial Order", kind: "initialOrder" as const },
];

/** Same seed shape tableLabel.ts parses: English type word + digits only. */
const ENGLISH_SEED_PREFIX_RE = /^(table|counter)\s+(\d+)$/i;

export function kitchenAllergenLabel(token: string, locale: Locale): string {
  const translate = (key: string): string => {
    const result = getTranslation(key, locale);
    return Array.isArray(result) ? result[0] || key : result;
  };
  return allergenDisplayName(token, translate, locale);
}

export function kitchenNoteLabels(locale: Locale): KitchenNoteLabels {
  const read = (key: string): string => {
    const result = getTranslation(`kitchenDisplay.${key}`, locale);
    return Array.isArray(result) ? result[0] || key : result;
  };
  return {
    additionalItems: read("notes.additionalItems"),
    initialOrder: read("notes.initialOrder"),
    table: read("location.table"),
    counter: read("location.counter"),
  };
}

/** Starts the note checkout writes; services.MissingChoicePrefix in the backend. */
const MISSING_CHOICE_PREFIX = "Not chosen: ";

/** Checkout wrote this note, not the guest. */
export const isMissingChoiceNote = (note: string | null | undefined): boolean =>
  note?.startsWith(MISSING_CHOICE_PREFIX) ?? false;

/**
 * The note on one dish. Checkout notes in English which required options were
 * not chosen inside a bundle; a guest's own words stay as they are.
 */
export function localizeItemNote(
  note: string | null | undefined,
  locale: Locale,
): string {
  if (!note || !isMissingChoiceNote(note)) return note ?? "";
  const text = getTranslation("kitchenDisplay.notes.notChosen", locale);
  return String(text).replace(
    "{options}",
    note.slice(MISSING_CHOICE_PREFIX.length),
  );
}

export function localizeKitchenOrderNote(
  note: string,
  labels: KitchenNoteLabels,
): string {
  const trimmed = note.trim();
  for (const { suffix, kind } of GUEST_NOTE_CHROME) {
    const needle = ` - ${suffix}`;
    if (
      trimmed.length <= needle.length ||
      !trimmed.toLowerCase().endsWith(needle.toLowerCase())
    ) {
      continue;
    }
    let prefix = trimmed.slice(0, trimmed.length - needle.length);
    const seed = ENGLISH_SEED_PREFIX_RE.exec(prefix.trim());
    if (seed) {
      const word =
        seed[1].toLowerCase() === "counter" ? labels.counter : labels.table;
      if (word && !word.includes(".")) {
        // Guard: a failed lookup returns the key path — keep English then.
        prefix = `${word} ${seed[2]}`;
      }
    }
    return `${prefix} - ${labels[kind]}`;
  }
  return note;
}

/**
 * `menu.tableLabel` of every guest language, lower case. A fixed list, because
 * a note with any other word may be something a cook has to read.
 */
const GUEST_TABLE_WORDS: ReadonlySet<string> = new Set([
  "table",
  "mesa",
  "tisch",
  "bord",
  "tavolo",
  "tafel",
  "stolik",
  "стол",
  "masa",
  "bàn",
  "テーブル",
  "테이블",
  "桌号",
  "โต๊ะ",
  "टेबल",
  "طاولة",
]);

/**
 * True when the note is only what guest checkout writes by itself for a first
 * order ("Table 1 - Initial Order") and names this order's own table. The table
 * word is in the guest's language ("Mesa 1", "Tisch 1").
 */
function isAutomaticFirstOrderNote(
  note: string,
  tableName: string,
  labels: KitchenNoteLabels,
): boolean {
  const name = tableName.trim();
  const trimmed = note.trim();
  if (!name || /[\r\n]/.test(trimmed)) return false;
  const lower = trimmed.toLowerCase();
  const suffix = ["Initial Order", labels.initialOrder]
    .map((text) => ` - ${text}`.toLowerCase())
    .find((text) => lower.endsWith(text));
  if (!suffix) return false;
  const place = lower.slice(0, lower.length - suffix.length).trim();
  const own = name.toLowerCase();
  if (place === own) return true;
  const seed = ENGLISH_SEED_PREFIX_RE.exec(name);
  const ending = ` ${seed ? seed[2] : own}`;
  return (
    place.endsWith(ending) &&
    GUEST_TABLE_WORDS.has(place.slice(0, place.length - ending.length))
  );
}

/**
 * The note to show on screen: empty when the headline already says everything
 * the automatic note does. Pass the table's name only if the headline shows it.
 */
export function visibleKitchenOrderNote(
  note: string | null | undefined,
  labels: KitchenNoteLabels,
  headlineTableName?: string | null,
): string {
  if (!note?.trim()) return "";
  if (
    headlineTableName &&
    isAutomaticFirstOrderNote(note, headlineTableName, labels)
  ) {
    return "";
  }
  return localizeKitchenOrderNote(note, labels);
}

/**
 * "{count} items to prepare" with a proper singular form (#827). Operator
 * copy has no ICU plural engine; `countKey` picks `_one` vs `_other`.
 */
export function kitchenItemsToPrepareLabel(
  count: number,
  locale: Locale,
): string {
  const key = `businessDashboard.dashboard.kitchenManager.order.${countKey(
    "itemsToPrepare",
    count,
  )}`;
  const result = getTranslation(key, locale);
  const text = Array.isArray(result) ? result[0] || key : result;
  return text.replace("{count}", String(count));
}
