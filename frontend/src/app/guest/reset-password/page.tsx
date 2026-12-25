import { Metadata } from "next";
import GuestResetPasswordClient from "./GuestResetPasswordClient";
import { GuestTranslationProvider } from "@/i18n/GuestTranslationProvider";
import { resolveGuestLocaleFromRequest } from "@/i18n/guestLocale.server";
import { loadGuestMessages } from "@/i18n/guestMessages.server";

// The page behind the link in a guest's password-reset email. Guest-facing, so
// it runs under the 21-locale guest tier, unlike the operator /reset-password.
export async function generateMetadata(): Promise<Metadata> {
  const guestLocale = await resolveGuestLocaleFromRequest(undefined);
  const messages = await loadGuestMessages(guestLocale.locale);
  const auth = messages.customerAuth as { reset?: { title?: string } };
  return {
    title: auth?.reset?.title || "Choose a new password",
    // A guest who installs this page must not get the operator app.
    manifest: null,
    robots: { index: false, follow: false },
  };
}

interface GuestResetPasswordPageProps {
  searchParams?: Promise<Record<string, string | string[] | undefined>>;
}

export default async function GuestResetPasswordPage({
  searchParams,
}: GuestResetPasswordPageProps) {
  const sp = searchParams ? await searchParams : {};
  const rawLang = Array.isArray(sp.lang) ? sp.lang[0] : sp.lang;
  const guestLocale = await resolveGuestLocaleFromRequest(rawLang);
  const initialMessages = await loadGuestMessages(guestLocale.locale);

  return (
    <GuestTranslationProvider
      businessId={undefined}
      initialLanguage={guestLocale.locale}
      initialMessages={initialMessages}
      preferInitialLanguage={guestLocale.isExplicit}
    >
      <GuestResetPasswordClient />
    </GuestTranslationProvider>
  );
}
