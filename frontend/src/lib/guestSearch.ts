/**
 * Comparison form for guest menu searches: "Jamón " and "jamon" are equal.
 * Only the Latin combining range is stripped; a generic \p{M} strip would
 * remove the vowel signs of Hindi, Thai and Arabic. For comparing only, never
 * for display or for the value of the search field.
 */
export function normalizeGuestSearch(value: string | null | undefined): string {
  return (value ?? "")
    .toLowerCase()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

/** True when `value` contains the query. A blank query matches everything. */
export function guestTextMatchesSearch(
  value: string | null | undefined,
  query: string,
): boolean {
  const q = normalizeGuestSearch(query);
  return !q || normalizeGuestSearch(value).includes(q);
}
