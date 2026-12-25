"use client";

import { useEffect, useRef, useSyncExternalStore } from "react";
import {
  toast,
  ToastBar,
  Toaster,
  useToaster,
  useToasterStore,
  type ToasterProps,
} from "react-hot-toast";

let screensWithToastsBelow = 0;
const listeners = new Set<() => void>();
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => void listeners.delete(listener);
};

/** Shows toasts at the bottom while mounted, for a screen whose top is in use. */
export function useToastsBelow(): void {
  useEffect(() => {
    const change = (by: number) => {
      screensWithToastsBelow += by;
      listeners.forEach((listener) => listener());
    };
    change(1);
    return () => change(-1);
  }, []);
}

/**
 * The app's toasts. react-hot-toast stops every timer while the pointer is over
 * a toast and waits for it to leave. A finger never leaves: after a tap on a
 * toast that closes, all later ones stayed. So only a mouse may stop them, and
 * only while it is over one: a clicked toast can vanish under it unnoticed.
 */
export function AppToaster(props: ToasterProps) {
  const { handlers } = useToaster(props.toastOptions);
  const { endPause } = handlers;
  const { pausedAt } = useToasterStore();
  const below = useSyncExternalStore(
    subscribe,
    () => screensWithToastsBelow > 0,
    () => false,
  );
  const usesMouse = useRef(true);
  const boxRef = useRef<HTMLDivElement>(null);
  const endPauseRef = useRef(endPause);
  endPauseRef.current = endPause;

  useEffect(() => {
    const note = (event: PointerEvent) => {
      usesMouse.current = event.pointerType === "mouse";
      if (!boxRef.current?.contains(event.target as Node)) {
        endPauseRef.current(); // Does nothing unless the timers are stopped.
      }
    };
    const options = { capture: true, passive: true };
    window.addEventListener("pointerdown", note, options);
    window.addEventListener("pointermove", note, options);
    return () => {
      window.removeEventListener("pointerdown", note, options);
      window.removeEventListener("pointermove", note, options);
    };
  }, []);

  useEffect(() => {
    if (pausedAt && !usesMouse.current) endPause();
  }, [pausedAt, endPause]);

  return (
    // Keeps toasts readable and usable while a dialog hides the rest of the page.
    <div ref={boxRef} data-react-aria-top-layer="true">
      <Toaster {...props} position={below ? "bottom-center" : props.position}>
        {(item) => (
          <div
            role="presentation"
            onClick={() => {
              // Notices with buttons of their own close through those.
              if (item.type !== "loading" && typeof item.message === "string") {
                toast.dismiss(item.id);
              }
            }}
          >
            <ToastBar toast={item} position={item.position ?? (below ? "bottom-center" : props.position)} />
          </div>
        )}
      </Toaster>
    </div>
  );
}
