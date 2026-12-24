import { useState } from "react";

/**
 * L3-13 / S-10: remount key for NextUI (and hand-rolled) modals.
 *
 * Reopening a modal during its exit fade reuses the previous React subtree
 * and resurrects stale form values. Bump a counter each time `isOpen` becomes
 * true and put it on `ModalContent` (or the dialog body) as `key={openKey}`.
 *
 * The key changes during render, not in an effect: an effect would remount a
 * `ModalContent` that is already open. react-aria exposes only the element it
 * saw when the modal opened and marks everything added later `aria-hidden`, so
 * the remounted dialog would stay hidden from screen readers.
 */
export function useModalOpenKey(isOpen: boolean): number {
  const [openKey, setOpenKey] = useState(0);
  const [wasOpen, setWasOpen] = useState(isOpen);
  if (isOpen !== wasOpen) {
    setWasOpen(isOpen);
    if (isOpen) {
      setOpenKey(openKey + 1);
    }
  }
  return openKey;
}
