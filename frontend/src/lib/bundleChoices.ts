import type { BundleItemRef, MenuItemOption } from "@/api/business";
import { asDollars, roundDollars, type Dollars } from "@/types/money";
import { missingRequiredOptions } from "./requiredOptions";

/** What the guest chose for one unit of a dish inside a bundle. */
export interface BundleChoice {
  menuItemId: string;
  name: string;
  options: Array<{ id?: string; name: string; price_change: number }>;
}

/** One unit of a dish the guest can choose options for. */
export interface BundleDish {
  menuItemId: string;
  name: string;
  options: MenuItemOption[];
  /** Position among the units of this dish; both 1 when there is only one. */
  unit: number;
  units: number;
}

type DishLookup = (
  menuItemId: string,
) => { name: string; options?: MenuItemOption[] | null } | undefined;

/**
 * The dishes to ask about before a bundle goes into the cart, one entry per
 * unit. Empty when no dish has a required option: such a bundle is added with
 * one tap, as it was before bundles had choices.
 */
export function bundleDishesToChoose(
  refs: readonly BundleItemRef[],
  dishById: DishLookup,
): BundleDish[] {
  const dishes = refs.flatMap((ref): BundleDish[] => {
    const dish = dishById(ref.menu_item_id);
    const options = dish?.options ?? [];
    if (!dish || options.length === 0) return [];
    const units = Math.max(1, ref.quantity || 1);
    return Array.from({ length: units }, (_, index) => ({
      menuItemId: ref.menu_item_id,
      name: dish.name,
      options,
      unit: index + 1,
      units,
    }));
  });
  return dishes.some(({ options }) => options.some((o) => o.is_required))
    ? dishes
    : [];
}

/** Whether a bundle in the cart still misses a required option. */
export function bundleNeedsChoice(
  refs: readonly BundleItemRef[],
  dishById: DishLookup,
  choices: readonly BundleChoice[] | undefined,
): boolean {
  const left = [...(choices ?? [])];
  return bundleDishesToChoose(refs, dishById).some((dish) => {
    const index = left.findIndex((c) => c.menuItemId === dish.menuItemId);
    const [choice] = index < 0 ? [] : left.splice(index, 1);
    return (
      missingRequiredOptions(dish.options, (option) =>
        Boolean(
          choice?.options.some((chosen) =>
            option.id ? chosen.id === option.id : chosen.name === option.name,
          ),
        ),
      ).length > 0
    );
  });
}

/** What the chosen options add to the price of one bundle. */
export const bundleExtras = (choices: readonly BundleChoice[]): number =>
  roundDollars(
    choices
      .flatMap(({ options }) => options)
      .reduce((sum, option) => sum + (option.price_change || 0), 0),
  );

/** Tells two cart lines of the same bundle apart. */
export const bundleChoicesKey = (
  choices: readonly BundleChoice[] | undefined,
): string =>
  (choices ?? [])
    .filter(({ options }) => options.length > 0)
    .map(
      ({ menuItemId, options }) =>
        `${menuItemId}:${options
          .map((option) => option.id || option.name)
          .sort()
          .join(",")}`,
    )
    .sort()
    .join("|");

export interface BundleChoicePayload {
  menu_item_id: string;
  options: Array<{
    id: string;
    name: string;
    price_change: Dollars;
    is_required: boolean;
  }>;
}

/**
 * The choices as the server reads them. Always a list, also when empty: that
 * tells the server this page can ask, so it refuses a missing required option.
 */
export const bundleChoicesPayload = (
  choices: readonly BundleChoice[] | undefined,
): BundleChoicePayload[] =>
  (choices ?? []).map(({ menuItemId, options }) => ({
    menu_item_id: menuItemId,
    options: options.map((option) => ({
      id: option.id ?? "",
      name: option.name,
      price_change: asDollars(option.price_change),
      is_required: false,
    })),
  }));
