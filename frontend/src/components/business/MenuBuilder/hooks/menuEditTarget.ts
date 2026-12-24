import type { MenuCategory, MenuItem } from "../../../../api/business";
import { menuItemManualAvailable } from "../menuAvailabilityFilter";

/**
 * An edit window outlives menu reloads, so the row it was opened on has to be
 * found again by id: after a colleague's change the old index can point at a
 * different dish, and saving would overwrite that one.
 *
 * Rows from old menus can have no id. They are matched by position and name.
 */
export function findCategoryIndex(
  menu: MenuCategory[],
  target: MenuCategory | null,
  openedAt: number | null,
): number {
  if (!target) return -1;
  if (target.id) return menu.findIndex((c) => c.id === target.id);
  if (openedAt === null) return -1;
  return menu[openedAt]?.name === target.name ? openedAt : -1;
}

/** Searches every category: the dish may have been moved meanwhile. */
export function findItemPosition(
  menu: MenuCategory[],
  target: MenuItem | null,
  openedAt: { categoryIndex: number | null; itemIndex: number | null },
): { categoryIndex: number; itemIndex: number } | null {
  if (!target) return null;
  if (target.id) {
    for (let categoryIndex = 0; categoryIndex < menu.length; categoryIndex++) {
      const itemIndex = (menu[categoryIndex].items ?? []).findIndex(
        (item) => item.id === target.id,
      );
      if (itemIndex >= 0) return { categoryIndex, itemIndex };
    }
    return null;
  }
  const { categoryIndex, itemIndex } = openedAt;
  if (categoryIndex === null || itemIndex === null) return null;
  return menu[categoryIndex]?.items?.[itemIndex]?.name === target.name
    ? { categoryIndex, itemIndex }
    : null;
}

const cents = (value: unknown): number => Math.round((Number(value) || 0) * 100);

const photos = (item: MenuItem): string[] =>
  item.images?.length ? item.images : item.image ? [item.image] : [];

const same = (a: unknown, b: unknown): boolean =>
  JSON.stringify(a) === JSON.stringify(b);

/**
 * Puts the operator's changes on top of the current stored dish. `opened` is
 * the dish as the form was filled from it, so a field that still equals it was
 * not touched and keeps the stored value (a colleague's price, a sold-out mark).
 */
export function rebaseItemEdit(
  opened: MenuItem,
  edited: MenuItem,
  stored: MenuItem,
): MenuItem {
  const available =
    edited.is_available === menuItemManualAvailable(opened)
      ? menuItemManualAvailable(stored)
      : edited.is_available;
  const images = same(photos(opened), photos(edited)) ? photos(stored) : photos(edited);
  const pick = <K extends keyof MenuItem>(key: K, normalize: (value: MenuItem[K]) => unknown) =>
    normalize(opened[key]) === normalize(edited[key]) ? stored[key] : edited[key];
  const list = (value: unknown) => JSON.stringify(value ?? []);
  const text = (value: unknown) => value ?? "";
  return {
    ...stored,
    name: pick("name", text) as string,
    description: pick("description", text) as string,
    price: pick("price", cents) as MenuItem["price"],
    cogs: pick("cogs", cents) as MenuItem["cogs"],
    options: pick("options", list) as MenuItem["options"],
    allergens: pick("allergens", list) as MenuItem["allergens"],
    dietary_tags: pick("dietary_tags", list) as MenuItem["dietary_tags"],
    image: images[0] ?? "",
    images,
    is_available: available,
    manual_available: available,
  };
}
