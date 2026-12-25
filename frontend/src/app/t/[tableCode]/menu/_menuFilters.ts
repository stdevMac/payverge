import { dishMatchesDiets } from "@/lib/guestDietary";

/** Diets a guest can ask for, in the order they are shown. */
const DIET_FILTERS = [
  "vegetarian",
  "vegan",
  "gluten-free",
  "dairy-free",
  "nut-free",
] as const;

/** An allergen filter hides dishes: "without:nuts". */
const ALLERGEN_PREFIX = "without:";

interface FilterableDish {
  dietary_tags?: string[] | null;
  allergens?: string[] | null;
}

/** The allergen id of an allergen filter, null for a diet. */
export function allergenOfFilter(filter: string): string | null {
  return filter.startsWith(ALLERGEN_PREFIX)
    ? filter.slice(ALLERGEN_PREFIX.length)
    : null;
}

/** Only what the dishes of this menu actually declare is worth a button. */
export function menuFiltersFor(dishes: readonly FilterableDish[]): {
  diets: string[];
  allergens: string[];
} {
  const tags = new Set(dishes.flatMap((dish) => dish.dietary_tags ?? []));
  const allergens = new Set(dishes.flatMap((dish) => dish.allergens ?? []));
  return {
    diets: DIET_FILTERS.filter((diet) => tags.has(diet)),
    allergens: Array.from(allergens, (id) => `${ALLERGEN_PREFIX}${id}`),
  };
}

export function dishMatchesFilters(
  dish: FilterableDish,
  filters: ReadonlySet<string>,
): boolean {
  const chosen = Array.from(filters);
  return (
    dishMatchesDiets(
      dish.dietary_tags,
      chosen.filter((filter) => allergenOfFilter(filter) === null),
    ) &&
    !chosen.some((filter) => {
      const allergen = allergenOfFilter(filter);
      return allergen !== null && dish.allergens?.includes(allergen);
    })
  );
}

/**
 * Every dish of a combined offer must pass. A component that is not on the menu
 * counts as not matching: its ingredients are unknown.
 */
export function bundleMatchesFilters(
  components: ReadonlyArray<FilterableDish | undefined>,
  filters: ReadonlySet<string>,
): boolean {
  if (filters.size === 0) return true;
  return (
    components.length > 0 &&
    components.every(
      (dish) => dish !== undefined && dishMatchesFilters(dish, filters),
    )
  );
}
