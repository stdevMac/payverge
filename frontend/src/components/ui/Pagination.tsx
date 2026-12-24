"use client";

import React, { useCallback } from "react";
import {
  Pagination as NextUIPagination,
  type PaginationProps,
} from "@nextui-org/react";

/**
 * NextUI Pagination renders its pages as `<li role="button">` inside a `<ul>`,
 * so screen readers meet a list without list items. NextUI has no prop for the
 * list element: this drops its list role and leaves a navigation landmark with
 * buttons. The list element stays the same for the life of the component.
 */
export function Pagination(props: Omit<PaginationProps, "ref">) {
  const dropListRole = useCallback((nav: HTMLElement | null) => {
    nav
      ?.querySelector('ul[data-slot="wrapper"]')
      ?.setAttribute("role", "presentation");
  }, []);
  return <NextUIPagination {...props} ref={dropListRole} />;
}
