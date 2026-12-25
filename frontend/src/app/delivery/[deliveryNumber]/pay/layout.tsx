import type { Metadata } from "next";
import type { ReactNode } from "react";
import { guestPageTitle } from "@/i18n/guestPageTitle.server";

// SEO-0.5: guest delivery pages are token URLs — never indexable. The pay page
// is a client component, so the robots directive lives in this server layout.
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: await guestPageTitle("deliveryPay", "title"),
    // A guest who installs this page must not get the operator app.
    manifest: null,
    robots: { index: false, follow: false },
  };
}

export default function DeliveryPayLayout({ children }: { children: ReactNode }) {
  return children;
}
