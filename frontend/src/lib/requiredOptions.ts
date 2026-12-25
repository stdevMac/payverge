import type { MenuItemOption } from "@/api/business";

/**
 * Names of the required options that are not chosen yet. The server refuses a
 * guest order without them.
 */
export function missingRequiredOptions(
  options: readonly MenuItemOption[] | null | undefined,
  isChosen: (option: MenuItemOption, index: number) => boolean,
): string[] {
  return (options ?? [])
    .filter((option, index) => option.is_required && !isChosen(option, index))
    .map((option) => option.name);
}

/**
 * The same for a cart line, whose chosen options are stored as add-ons. Their
 * names stay in the language they were chosen in, so the id decides if there is
 * one.
 */
export function requiredOptionsNotInCart(
  options: readonly MenuItemOption[] | null | undefined,
  addOns: ReadonlyArray<{ id?: string; name: string }> | null | undefined,
): string[] {
  return missingRequiredOptions(options, (option) =>
    Boolean(
      addOns?.some((addOn) =>
        option.id ? addOn.id === option.id : addOn.name === option.name,
      ),
    ),
  );
}
