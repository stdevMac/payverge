"use client";

import { useEffect, useRef } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";

/**
 * Puts a search from a link ("open this dish") into the section's search box.
 *
 * The first value is read by the section itself. The dashboard shows a section
 * before its new address arrives, so the search may only be there a moment
 * later, or change while the section stays open. Without a search in the
 * address the box keeps what the operator typed.
 *
 * Once read, the search leaves the address: the box is the operator's from then
 * on, and opening the same dish again is a change that fills the box again.
 */
export function useSearchFromAddress(
  param: string,
  setSearch: (value: string) => void,
): void {
  const params = useSearchParams();
  const pathname = usePathname();
  const router = useRouter();
  const value = params?.get(param) ?? "";
  const seenRef = useRef(value);
  useEffect(() => {
    if (value && seenRef.current !== value) setSearch(value);
    seenRef.current = value;
    if (!value) return;
    const rest = new URLSearchParams(params?.toString());
    rest.delete(param);
    const search = rest.toString();
    router.replace(`${pathname ?? ""}${search && `?${search}`}`, {
      scroll: false,
    });
  }, [param, params, pathname, router, setSearch, value]);
}
