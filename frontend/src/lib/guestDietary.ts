/**
 * True when a dish suits every chosen diet. A guest who picks "vegan" and
 * "gluten-free" needs both at once. Vegan food is vegetarian too, whether or
 * not the restaurant ticked both boxes.
 */
export function dishMatchesDiets(
  tags: readonly string[] | null | undefined,
  diets: readonly string[],
): boolean {
  return diets.every(
    (diet) =>
      tags?.includes(diet) ||
      (diet === "vegetarian" && Boolean(tags?.includes("vegan"))),
  );
}
