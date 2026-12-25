import { useEffect, useRef } from "react";

const MARK = "payvergeModal";

interface Layer {
  onBack: () => void;
}
/** Every open dialog, the one on top last. They share one history entry. */
const layers: Layer[] = [];

let removal: ReturnType<typeof setTimeout> | null = null;
let isRemoving = false;
let ownEvent: Event | null = null;
/** Where the entry was added, to recognise it without its mark. */
let entry: { length: number; address: string } | null = null;
/** Address changes that wait until the entry is gone. */
let waiting: (() => void)[] = [];

/** Opening a bill writes `?billId=` around the time its dialog appears. */
const currentAddress = () => {
  const url = new URL(window.location.href);
  url.searchParams.delete("billId");
  return url.href;
};

const isOnMark = () =>
  Boolean((window.history.state as Record<string, unknown> | null)?.[MARK]);

/**
 * The entry is still on top. A refresh or replace behind the dialog rewrites
 * its state and drops the mark, but adds no entry. After a move to another
 * address it is left alone: stepping back would undo that move.
 */
const isEntryOnTop = () =>
  isOnMark() ||
  (entry !== null &&
    entry.length === window.history.length &&
    entry.address === currentAddress());

function addEntry(): void {
  if (isOnMark()) return;
  window.history.pushState({ [MARK]: true }, "");
  entry = { length: window.history.length, address: currentAddress() };
}

function runWaiting(): void {
  if (layers.length > 0) return;
  const runs = waiting;
  waiting = [];
  runs.forEach((run) => run());
}

/** Steps off the entry of a closed dialog without acting as a Back press. */
function removeEntry(): void {
  isRemoving = true;
  entry = null;
  window.addEventListener(
    "popstate",
    (event) => {
      isRemoving = false;
      ownEvent = event;
      runWaiting();
    },
    { once: true },
  );
  window.history.back();
}

function onPopState(event: Event): void {
  // Put it back first: the dialog may stay open to ask about unsaved text.
  addEntry();
  if (isRemoving || event === ownEvent) return;
  // One listener for all, so a dialog closed by this press cannot pass it on.
  layers[layers.length - 1]?.onBack();
}

function openLayer(layer: Layer): void {
  // A dialog on top of another one, or right after one, uses the same entry.
  const isShared = (layers.length > 0 || removal !== null) && isEntryOnTop();
  if (removal) clearTimeout(removal);
  removal = null;
  if (!isShared) addEntry();
  if (layers.length === 0) window.addEventListener("popstate", onPopState);
  layers.push(layer);
}

function closeLayer(layer: Layer): void {
  layers.splice(layers.indexOf(layer), 1);
  if (layers.length > 0) return;
  window.removeEventListener("popstate", onPopState);
  removal = setTimeout(() => {
    removal = null;
    // After a move to another page the entry is no longer on top.
    if (typeof window === "undefined") return;
    if (isEntryOnTop()) {
      removeEntry();
    } else {
      entry = null;
      runWaiting();
    }
  });
}

/**
 * Makes the browser's Back button act on an open dialog instead of leaving the
 * page under it. An extra history entry with the same address takes the Back
 * press; it is removed again when the dialog closes any other way. With
 * dialogs on top of each other, Back reaches only the top one.
 */
export function useBackToClose(isOpen: boolean, onBack: () => void): void {
  const latest = useRef(onBack);
  useEffect(() => {
    latest.current = onBack;
  });

  useEffect(() => {
    if (!isOpen) return;
    const layer: Layer = { onBack: () => latest.current() };
    openLayer(layer);
    return () => closeLayer(layer);
  }, [isOpen]);
}

/** Some dialog is open, so `afterBackToClose` would wait for it. */
export const isDialogOpen = (): boolean => layers.length > 0;

/**
 * Runs an address change (`router.replace`) that belongs to closing a dialog.
 * Done at once, the step back off the dialog's entry would undo it.
 */
export function afterBackToClose(run: () => void): void {
  if (layers.length === 0 && removal === null && !isRemoving) run();
  else waiting.push(run);
}
