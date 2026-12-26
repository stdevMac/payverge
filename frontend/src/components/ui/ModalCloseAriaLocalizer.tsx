"use client";

/**
 * F4: NextUI Modal hardcodes aria-label="Close" on the visible X button
 * (`getCloseButtonProps` in @nextui-org/modal) and cloneElement forces that
 * label onto any custom `closeButton` too — there is no prop override.
 *
 * This client observer rewrites English "Close" on dialog close controls to
 * the chrome locale string (e.g. "Cerrar") whenever a modal mounts or
 * re-renders — including after an in-app guest es-AR switch (#26). Dismiss
 * is handled separately via NextUIProvider locale → @react-aria I18nProvider,
 * except in the guest languages react-aria has no messages for.
 */
import { useEffect } from "react";
import { usePageChromeLocale } from "@/i18n/useChromeLocale";
import { modalCloseAriaLabel, toReactAriaLocale } from "./modalCloseLabel";

const ENGLISH_CLOSE = "Close";
// Only the English hardcode is rewritten, never an already localized label.
const CLOSE_BUTTONS =
  '[role="dialog"] button[aria-label="Close"], [aria-modal="true"] button[aria-label="Close"]';
const DISMISS_BUTTONS = 'button[aria-label="Dismiss"]';

function rewriteCloseLabels(label: string, selector: string) {
  document.querySelectorAll(selector).forEach((el) => {
    el.setAttribute("aria-label", label);
    el.setAttribute("data-payverge-close-localized", "1");
  });
}

export function ModalCloseAriaLocalizer({
  requestLocale,
}: {
  requestLocale?: string | null;
}) {
  const locale = usePageChromeLocale(requestLocale);
  const label = modalCloseAriaLabel(locale);
  const selector =
    toReactAriaLocale(locale) === "en-US"
      ? `${CLOSE_BUTTONS}, ${DISMISS_BUTTONS}`
      : CLOSE_BUTTONS;

  useEffect(() => {
    if (label === ENGLISH_CLOSE) {
      // English operator UI — leave NextUI defaults alone.
      return;
    }

    rewriteCloseLabels(label, selector);

    const observer = new MutationObserver(() => {
      rewriteCloseLabels(label, selector);
    });
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["aria-label"],
    });
    return () => observer.disconnect();
  }, [label, selector]);

  return null;
}
