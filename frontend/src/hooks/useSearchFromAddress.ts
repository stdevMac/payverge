"use client";

import { useEffect, useRef } from "react";
import { useSearchParams } from "next/navigation";

/**
 * Puts a search from a link ("open this dish") into the section's search box.
 *
 * The first value is read by the section itself. The dashboard shows a section
 * before its new address arrives, so the search may only be there a moment
 * later, or change while the section stays open. Without a search in the
 * address the box keeps what the operator typed.
 */
export function useSearchFromAddress(
  param: string,
  setSearch: (value: string) => void,
): void {
  const value = useSearchParams()?.get(param) ?? "";
  const seenRef = useRef(value);
  useEffect(() => {
    if (seenRef.current === value) return;
    seenRef.current = value;
    if (value) setSearch(value);
  }, [value, setSearch]);
}
