import type { BillWithItemsResponse, TableByCodeResponse } from "@/api/bills";

/**
 * What this phone last read about its table, kept while the page lives. All
 * phones at a table share one budget of reads; when the server refuses one
 * (429) a page shows this and tries again quietly, instead of losing the dishes
 * or the bill the guest just had on screen.
 */
export const RECENT_TABLE_MS = 5 * 60 * 1000;
const TABLE_KEPT_MS = 30 * 60 * 1000;
const BILL_KEPT_MS = 5 * 60 * 1000;
/** A phone sits at one table; a few languages of it are enough. */
const MAX_TABLES = 4;
const ENDED = new Set<string>(["paid", "closed", "voided"]);

const tables = new Map<string, { at: number; value: TableByCodeResponse }>();
let bill: { code: string; at: number; value: BillWithItemsResponse } | null =
  null;

const codeKey = (tableCode: string) => tableCode.trim().toUpperCase();
const tableKey = (tableCode: string, language: string) =>
  `${codeKey(tableCode)}|${language}`;

export function rememberTable(
  tableCode: string,
  language: string,
  value: TableByCodeResponse,
): void {
  if (!value?.table) return;
  const key = tableKey(tableCode, language);
  tables.delete(key);
  tables.set(key, { at: Date.now(), value });
  for (const oldest of tables.keys()) {
    if (tables.size <= MAX_TABLES) break;
    tables.delete(oldest);
  }
}

export function recallTable(
  tableCode: string,
  language: string,
  maxAgeMs: number = TABLE_KEPT_MS,
): TableByCodeResponse | null {
  const kept = tables.get(tableKey(tableCode, language));
  return kept && Date.now() - kept.at < maxAgeMs ? kept.value : null;
}

/** An answer without a bill is remembered too: it ends the one before it. */
export function rememberOpenBill(
  tableCode: string,
  value: BillWithItemsResponse,
): void {
  // Shown from memory: it does not get younger by that.
  if (bill && bill.value === value) return;
  const open = value?.bill && !ENDED.has(value.bill.status);
  bill = open ? { code: codeKey(tableCode), at: Date.now(), value } : null;
}

export function forgetOpenBill(): void {
  bill = null;
}

export function recallOpenBill(tableCode: string): BillWithItemsResponse | null {
  return bill &&
    bill.code === codeKey(tableCode) &&
    Date.now() - bill.at < BILL_KEPT_MS
    ? bill.value
    : null;
}

export function clearGuestReadMemory(): void {
  tables.clear();
  bill = null;
}

/** The server asked this phone to wait. */
export function isRefusedRead(error: unknown): boolean {
  const failure = error as
    | { name?: string; status?: number; response?: { status?: number } }
    | null
    | undefined;
  return (
    failure?.name === "RateLimitCooldownError" ||
    (failure?.response?.status ?? failure?.status) === 429
  );
}
