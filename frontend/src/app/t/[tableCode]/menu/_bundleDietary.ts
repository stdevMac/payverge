/**
 * A bundle satisfies a dietary filter only if EVERY component carries that
 * tag. A component that cannot be resolved on the menu counts as not matching:
 * its ingredients are unknown.
 */
export function bundleMatchesDietary(
  components: ReadonlyArray<{ dietary_tags?: string[] } | undefined>,
  dietaryFilters: readonly string[],
): boolean {
  if (dietaryFilters.length === 0) return true;
  return dietaryFilters.some(
    (filter) =>
      components.length > 0 &&
      components.every((item) => item?.dietary_tags?.includes(filter) ?? false),
  );
}
