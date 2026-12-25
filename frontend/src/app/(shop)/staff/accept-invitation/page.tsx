import { Metadata } from "next";
import { headers } from "next/headers";
import AcceptInvitationClient from "./AcceptInvitationClient";
import { getTranslation } from "@/i18n/getTranslation";
import { resolveOperatorLocale } from "@/i18n/htmlLangDir";
import {
  pageOpenGraphFromCanonical,
  siteTwitterDefaults,
} from "@/lib/seo/openGraphImages";

// #881: the tab title stayed "Accept invitation — Payverge" for a Spanish
// staffer even though the page body was translated. Same operator-locale
// header the sibling /staff/login page reads.
export async function generateMetadata(): Promise<Metadata> {
  const requestHeaders = await headers();
  const locale = resolveOperatorLocale(requestHeaders.get("x-payverge-locale"));
  // What a chat app shows for the link. It names nobody: anyone who sees the
  // chat sees the preview.
  const preview = {
    title: getTranslation("staffInvitation.previewTitle", locale) as string,
    description: getTranslation(
      "staffInvitation.previewDescription",
      locale,
    ) as string,
  };
  return {
    title: getTranslation("staffInvitation.metaTitle", locale) as string,
    description: getTranslation(
      "staffInvitation.metaDescription",
      locale,
    ) as string,
    robots: { index: false, follow: true },
    openGraph: {
      ...pageOpenGraphFromCanonical({ ...preview, url: "", locale }),
      // An address without the token would send people to a dead page.
      url: undefined,
    },
    twitter: siteTwitterDefaults(preview),
  };
}

export default function AcceptInvitationPage() {
  return <AcceptInvitationClient />;
}
