import { getPublicConfig } from "@/config/publicConfig";
import type { Metadata } from "next";
import Maintenance from "@/components/Maintenance";
import NotFoundClient from "./NotFoundClient";
import {
  getNotFoundCopy,
  getNotFoundMetadata,
} from "@/i18n/notFoundPage.server";

// not-found.tsx must be a server component for route metadata to take effect;
// client components can't export `metadata` or `generateMetadata`. The language
// is resolved here too, so the first HTML already speaks it (#721).
export function generateMetadata(): Promise<Metadata> {
  return getNotFoundMetadata("page");
}

export default async function NotFound() {
  const isMaintenanceMode = getPublicConfig().maintenanceMode;

  if (isMaintenanceMode) {
    return <Maintenance />;
  }

  return <NotFoundClient copy={await getNotFoundCopy("page")} />;
}
