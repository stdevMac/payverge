"use client";

import React, { useEffect, useRef } from "react";
import { Button } from "@nextui-org/react";

/** The second half of a double tap on "Add" lands within this time. */
const STRAY_TAP_MS = 400;

/**
 * The bar appears under the finger that just tapped "Add". Its own press must
 * start and end on it, and a press right after it appeared is not meant for it.
 */
export default function CartBar({
  onOpen,
  children,
}: {
  onOpen: () => void;
  children: React.ReactNode;
}) {
  const shownAt = useRef(0);
  useEffect(() => {
    shownAt.current = Date.now();
  }, []);

  return (
    // Large text on a phone: the total gets a line of its own. The bar is asked
    // for its width in rem, since a media query does not follow the text size.
    <div className="[container-type:inline-size]">
      <Button
        disableRipple
        onPress={() => {
          if (Date.now() - shownAt.current >= STRAY_TAP_MS) onOpen();
        }}
        className="flex h-auto min-h-12 w-full items-center justify-start gap-3 rounded-xl bg-ink-900 px-4 py-2 text-sm font-semibold text-white transition-colors hover:bg-ink-800 [@container_(max-width:17rem)]:flex-wrap"
      >
        {children}
      </Button>
    </div>
  );
}
