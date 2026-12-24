import { cache } from "react";
import { headers } from "next/headers";
import { lookupGuestTable } from "@/lib/guest/lookupGuestTable";
import { visitorAddressHeaders } from "@/lib/proxy/visitorAddress";

/**
 * lookupGuestTable for server components: one backend read per request, shared
 * by the layouts, the page and their metadata, counted against the visitor.
 */
export const requestGuestTable = cache(async (tableCode: string) =>
  lookupGuestTable(
    tableCode,
    "business",
    visitorAddressHeaders(await headers()),
  ),
);
