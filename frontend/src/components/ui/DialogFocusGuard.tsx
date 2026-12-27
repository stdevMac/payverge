"use client";

import { useEffect } from "react";

const DIALOG =
  '[role="dialog"][aria-modal="true"], [role="alertdialog"][aria-modal="true"]';

const isUsable = (element: HTMLElement) =>
  element.isConnected && !element.matches(":disabled");

/** On the page behind a dialog, and not in a list or menu opened from it. */
const isCovered = (element: Element) =>
  !element.closest(DIALOG) &&
  element.closest('[aria-hidden="true"], [inert]') !== null;

/**
 * A browser drops the focus to the page when the focused control is disabled or
 * removed, as while a dialog saves. Tab then walks the page behind the dialog
 * and Escape does nothing. This keeps the focus on the dialog itself meanwhile,
 * and returns it to the control once that can be used again, also after a second
 * dialog on top (a PIN prompt) has closed. When the control that opened that
 * second dialog is gone, the focus is handed to the page behind the first one;
 * that is undone too. Mounted once, for every dialog.
 */
export function DialogFocusGuard() {
  useEffect(() => {
    /** Dialogs that had the focus, the one on top last. */
    let dialogs: HTMLElement[] = [];
    const lastControl = new WeakMap<Element, HTMLElement>();
    /** The control that gets the focus back once it can take it. */
    const waiting = new WeakMap<Element, HTMLElement>();
    let pageControl: HTMLElement | null = null;
    let pageWaiting: HTMLElement | null = null;
    let frame = 0;

    const restore = () => {
      const active = document.activeElement;
      dialogs = dialogs.filter((el) => el.isConnected && el.matches(DIALOG));
      const dialog = dialogs[dialogs.length - 1];
      const isLost =
        !active ||
        active === document.body ||
        active.matches(":disabled") ||
        (dialog !== undefined && isCovered(active));

      if (!dialog) {
        const control = pageWaiting;
        pageWaiting = null;
        if (isLost && control && isUsable(control)) {
          control.focus({ preventScroll: true });
        }
        return;
      }
      if (isLost && !waiting.has(dialog)) {
        const control = lastControl.get(dialog);
        if (control) waiting.set(dialog, control);
      }
      const control = waiting.get(dialog);
      if (control && !control.isConnected) waiting.delete(dialog);
      if (control && isUsable(control) && (isLost || active === dialog)) {
        control.focus({ preventScroll: true });
      } else if (isLost) {
        dialog.focus({ preventScroll: true });
      }
    };

    const insideDialogs = new MutationObserver(restore);
    // Dialogs are children of <body>. When one closes, NextUI gives the focus
    // back in the next frame; look only after that.
    const restoreSoon = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        frame = requestAnimationFrame(restore);
      });
    };
    const dialogsThemselves = new MutationObserver(restoreSoon);
    dialogsThemselves.observe(document.body, { childList: true });

    const onFocusIn = (event: FocusEvent) => {
      const target = event.target;
      if (!(target instanceof HTMLElement)) return;
      const dialog = target.closest<HTMLElement>(DIALOG);
      if (!dialog) {
        pageControl = target;
        if (dialogs.length > 0) restoreSoon();
        return;
      }
      if (!dialogs.includes(dialog)) {
        if (dialogs.length === 0) {
          pageWaiting =
            pageControl && !isUsable(pageControl) ? pageControl : null;
        }
        dialogs.push(dialog);
        insideDialogs.observe(dialog, {
          subtree: true,
          childList: true,
          attributes: true,
          attributeFilter: ["disabled"],
        });
      }
      if (target === dialog) return;
      lastControl.set(dialog, target);
      waiting.delete(dialog);
    };
    // After a tap elsewhere the old control must not take the focus again: on
    // a phone that would open the keyboard. A tapped control records itself.
    const onPointerDown = (event: Event) => {
      const dialog =
        event.target instanceof Element ? event.target.closest(DIALOG) : null;
      if (dialog) {
        lastControl.delete(dialog);
        waiting.delete(dialog);
      } else {
        pageControl = null;
      }
    };

    document.addEventListener("focusin", onFocusIn);
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => {
      cancelAnimationFrame(frame);
      insideDialogs.disconnect();
      dialogsThemselves.disconnect();
      document.removeEventListener("focusin", onFocusIn);
      document.removeEventListener("pointerdown", onPointerDown, true);
    };
  }, []);
  return null;
}
