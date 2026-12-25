import type { Bundle, BundleItemRef } from "@/api/business";

/** The dishes of a bundle; the backend sends them as an array or as JSON text. */
export function parseBundleItems(items: Bundle["items"]): BundleItemRef[] {
  let list: unknown = items;
  if (typeof items === "string") {
    try {
      list = JSON.parse(items);
    } catch {
      return [];
    }
  }
  if (!Array.isArray(list)) return [];
  return list.map((item) =>
    typeof item === "string"
      ? { menu_item_id: item, quantity: 1 }
      : {
          menu_item_id: item.menu_item_id || item.id || "",
          name: item.name,
          quantity: item.quantity || 1,
        },
  );
}

type Dish = { id?: string; name: string };

/** Older bundles name a dish instead of giving its id. */
const isDish = (ref: BundleItemRef, dish: Dish) =>
  ref.menu_item_id === dish.id || ref.menu_item_id === dish.name;

/** Names of the bundles guests see now and lose when these dishes go. */
export function activeBundlesWith(bundles: Bundle[], dishes: Dish[]): string[] {
  return bundles
    .filter(
      (bundle) =>
        bundle.is_active &&
        parseBundleItems(bundle.items).some((ref) =>
          dishes.some((dish) => isDish(ref, dish)),
        ),
    )
    .map((bundle) => bundle.name);
}
