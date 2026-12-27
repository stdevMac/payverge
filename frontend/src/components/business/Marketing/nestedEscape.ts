/**
 * Escape pressed in an open list closes the list and not the drawer around it.
 * A closed dropdown has nothing to close, so there Escape is for the drawer.
 */
export function isNestedEscapeTarget(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    target.closest(
      '[role="listbox"],[role="option"],[role="combobox"][aria-expanded="true"],[aria-haspopup="listbox"][aria-expanded="true"]',
    ) !== null
  );
}
