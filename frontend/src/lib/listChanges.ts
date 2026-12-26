/**
 * Saves of a list that send only its changed and removed rows, so a page left
 * open cannot undo rows that were changed, added or removed elsewhere.
 */

/** Each stored row as last loaded or saved; "" once a failed save sent it. */
export type SavedRows<K> = Map<K, string>;

export function savedRows<K>(rows: Iterable<[K, unknown]>): SavedRows<K> {
  return new Map([...rows].map(([key, row]) => [key, JSON.stringify(row)]));
}

/** Calls `send` with the keys that differ from `saved`, if there are any. */
export async function saveRowChanges<K>(
  rows: Map<K, unknown>,
  saved: SavedRows<K>,
  send: (changed: K[], removed: K[]) => Promise<unknown>,
): Promise<void> {
  const current = savedRows(rows);
  const changed = [...current.keys()].filter((k) => current.get(k) !== saved.get(k));
  const removed = [...saved.keys()].filter((k) => !current.has(k));
  if (changed.length + removed.length === 0) return;
  // A failed save may have arrived, so the next one sends the same rows again.
  for (const key of [...changed, ...removed]) saved.set(key, "");
  await send(changed, removed);
  for (const key of changed) saved.set(key, current.get(key) as string);
  for (const key of removed) saved.delete(key);
}

/** A stored list whose rows have ids. New rows have a negative one here. */
export interface SavedList<T> {
  rows: SavedRows<number>;
  /** Server ids of rows that were new here. */
  ids: Map<number, number>;
  /** New rows of a failed save, which may have been stored. */
  unsure: Map<number, T>;
}

export function savedList<T extends { id: number }>(
  rows: T[],
  fields: (row: T) => object,
): SavedList<T> {
  return {
    rows: savedRows(rows.map((row) => [row.id, fields(row)])),
    ids: new Map(),
    unsure: new Map(),
  };
}

export async function saveListChanges<T extends { id: number }, F extends object>(
  rows: T[],
  saved: SavedList<T>,
  list: {
    /** What a person can set. */
    fields: (row: T) => F;
    load: () => Promise<T[]>;
    /** Whether a stored row is the new row that was sent. */
    isSame: (stored: T, sent: T) => boolean;
    save: (
      changes: Array<F & { id?: number }>,
      removed: number[],
    ) => Promise<{ ids?: number[] | null } | undefined>;
  },
): Promise<void> {
  const serverId = (id: number) => saved.ids.get(id) ?? (id > 0 ? id : undefined);
  if (saved.unsure.size > 0) {
    const stored = await list.load();
    for (const [id, sent] of saved.unsure) {
      const known = new Set([...saved.rows.keys()].map(serverId));
      const arrived = stored.find(
        (row) => !known.has(row.id) && list.isSame(row, sent),
      );
      if (arrived) saved.ids.set(id, arrived.id);
      else saved.rows.delete(id);
    }
    saved.unsure.clear();
  }
  const byId = new Map(rows.map((row) => [row.id, row]));
  await saveRowChanges(
    new Map(rows.map((row) => [row.id, list.fields(row)])),
    saved.rows,
    async (changed, removed) => {
      const sent = changed.map((id) => byId.get(id) as T);
      for (const row of sent) {
        if (serverId(row.id) === undefined) saved.unsure.set(row.id, row);
      }
      const reply = await list.save(
        sent.map((row) => ({ ...list.fields(row), id: serverId(row.id) })),
        removed.map(serverId).filter((id) => id !== undefined),
      );
      saved.unsure.clear();
      changed.forEach((id, i) => {
        const storedId = reply?.ids?.[i];
        if (storedId) saved.ids.set(id, storedId);
      });
    },
  );
}

/**
 * Social links that differ from the saved ones, where a missing link and an
 * empty one are the same. Null marks one that a failed save has sent.
 */
export function changedLinks(
  links: Record<string, string | undefined>,
  saved: Record<string, string | null | undefined>,
): Record<string, string> {
  return Object.fromEntries(
    Object.entries(links)
      .map(([network, link]) => [network, link ?? ""])
      .filter(
        ([network, link]) =>
          saved[network] === null || link !== (saved[network] ?? ""),
      ),
  );
}
