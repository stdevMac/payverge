"use client";

import React, { useSyncExternalStore } from "react";
import { createPortal } from "react-dom";

let slotElement: HTMLElement | null = null;
const listeners = new Set<() => void>();
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
};

/**
 * Ref of the place in the dashboard shell for the print station's status. The
 * station is mounted beside the shell, which comes and goes while a venue loads.
 */
export const printStationSlotRef = (element: HTMLElement | null) => {
  slotElement = element;
  listeners.forEach((listener) => listener());
};

/**
 * Renders the print station's status in the dashboard shell, below the content
 * that scrolls. Outside the shell it is a card in the bottom corner.
 */
export function PrintStationSlot({
  cardClassName,
  barClassName,
  children,
  ...rest
}: Omit<React.HTMLAttributes<HTMLDivElement>, "className" | "children"> & {
  "data-testid"?: string;
  cardClassName: string;
  barClassName: string;
  children: (inShell: boolean) => React.ReactNode;
}) {
  const slot = useSyncExternalStore(
    subscribe,
    () => slotElement,
    () => null,
  );

  const box = (
    <div {...rest} className={slot ? barClassName : cardClassName}>
      {children(slot !== null)}
    </div>
  );
  return slot ? createPortal(box, slot) : box;
}
