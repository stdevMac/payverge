import { useEffect, useRef, type RefObject } from "react";

/**
 * Initial focus for a NextUI `Modal` that opens from a dropdown menu item.
 * Pass the returned ref to `Modal`.
 *
 * After a virtual click (a screen reader activating the item) react-aria waits
 * for running transitions before it focuses the dialog, and gives up when focus
 * moved meanwhile. The closing menu gives focus back to its trigger first, so
 * the dialog never got focus and Escape did not close it. Taking focus as soon
 * as the dialog opens also stops the menu from restoring it.
 */
export function useDialogInitialFocus(
  isOpen: boolean | undefined,
): RefObject<HTMLElement | null> {
  const dialogRef = useRef<HTMLElement | null>(null);
  useEffect(() => {
    const dialog = dialogRef.current;
    if (isOpen && dialog && !dialog.contains(document.activeElement)) {
      dialog.focus({ preventScroll: true });
    }
  }, [isOpen]);
  return dialogRef;
}
