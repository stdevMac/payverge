const nameKey = (name: string) => name.trim().toLowerCase();

const NUMBERED = /^(.*?)(\d+)$/;

/** The stored name that `name` repeats (ignoring case), if any. */
export function findSameName(
  name: string,
  names: readonly string[],
): string | undefined {
  const key = nameKey(name);
  return key ? names.find((other) => nameKey(other) === key) : undefined;
}

/** `name` when it is free, else the next number: "Table 1" → "Table 3". */
export function freeTableName(name: string, names: readonly string[]): string {
  const taken = new Set(names.map(nameKey));
  const wanted = name.trim();
  if (!taken.has(nameKey(wanted))) return wanted;
  const [, prefix, digits] = NUMBERED.exec(wanted) ?? [null, `${wanted} `, "1"];
  let candidate = wanted;
  for (let n = Number(digits) + 1; taken.has(nameKey(candidate)); n++) {
    candidate = `${prefix}${String(n).padStart(digits.length, "0")}`;
  }
  return candidate;
}

/**
 * A name for the next table. Continues the numbering of the newest numbered
 * table ("Patio 4" → "Patio 5"), else starts from `firstName` ("Table 1").
 */
export function nextTableName(
  names: readonly string[],
  firstName: string,
): string {
  const last = [...names].reverse().find((name) => NUMBERED.test(name.trim()));
  return freeTableName(last ?? firstName, names);
}
