import type { DinerOrderabilityMap } from "./aiWaiterDinerTranscript";

/** Position of the vegetarian question in every language's `starterQuestions`. */
const VEGETARIAN_STARTER = 1;
const MAX_CATEGORY_STARTERS = 3;
const SOLD_OUT_STATES: ReadonlySet<string> = new Set([
  "manual_disabled",
  "inventory_out",
  "insufficient_stock",
]);

type StarterDish = {
  id?: unknown;
  is_available?: unknown;
  inventory_status?: unknown;
  name?: unknown;
  dietary_tags?: unknown;
};

export type ScriptedStarter = {
  question: string;
  /** Labelled dishes, when the answer is built here from the dietary tags. */
  vegetarianDishes?: string[];
};

function isSoldOut(dish: StarterDish, orderability: DinerOrderabilityMap) {
  const state =
    typeof dish.id === "string" ? orderability[dish.id]?.state : undefined;
  return (
    dish.is_available === false ||
    dish.inventory_status === "out_of_stock" ||
    SOLD_OUT_STATES.has(state ?? "")
  );
}

/**
 * Starters for the helper without a model: only questions it can answer. The
 * dietary answer comes from the owner's tags alone, never from a dish's name or
 * description, so a menu without tags does not offer the question. A dish that
 * is sold out is not suggested.
 */
export function getScriptedStarters(
  questions: readonly string[],
  menuData: readonly unknown[],
  itemOrderability: DinerOrderabilityMap = {},
): ScriptedStarter[] {
  const categories = menuData.flatMap((entry) => {
    const category = entry as { name?: unknown; items?: unknown } | null;
    return category && Array.isArray(category.items) && category.items.length > 0
      ? [{ name: category.name, items: category.items as StarterDish[] }]
      : [];
  });
  const vegetarianDishes = Array.from(
    new Set(
      categories
        .flatMap(({ items }) => items)
        .filter(
          (dish) =>
            Array.isArray(dish?.dietary_tags) &&
            !isSoldOut(dish, itemOrderability) &&
            dish.dietary_tags.some(
              (tag) => tag === "vegetarian" || tag === "vegan",
            ),
        )
        .map((dish) => dish.name)
        .filter((name): name is string => typeof name === "string" && !!name),
    ),
  );
  const vegetarianQuestion = questions[VEGETARIAN_STARTER];
  return [
    ...(vegetarianQuestion && vegetarianDishes.length > 0
      ? [{ question: vegetarianQuestion, vegetarianDishes }]
      : []),
    ...categories
      .map(({ name }) => name)
      .filter((name): name is string => typeof name === "string" && !!name.trim())
      .slice(0, MAX_CATEGORY_STARTERS)
      .map((question) => ({ question })),
  ];
}
