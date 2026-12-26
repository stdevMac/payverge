"use client";

import Link from "next/link";
import Image from "next/image";
import InstanceLogo from "@/components/instance/InstanceLogo";
import { getLocaleDirection } from "@/i18n/localeRegistry";
import type { NotFoundCopy } from "@/i18n/notFoundPage.server";
import { localizedPublicHref } from "@/i18n/publicPageRoutes";
import { brandLinks } from "@/config/brand";

export default function NotFoundClient({ copy }: { copy: NotFoundCopy }) {
  const { locale } = copy;
  const homeHref =
    locale === "es" || locale === "es-AR"
      ? localizedPublicHref(locale, "/")
      : "/";

  return (
    <main
      id="main-content"
      tabIndex={-1}
      // The root layout knows only the language of the address.
      lang={locale}
      dir={getLocaleDirection(locale)}
      className="min-h-screen flex flex-col justify-center items-center bg-warm-50 px-6"
    >
      <div className="max-w-lg w-full text-center">
        <InstanceLogo
          imgClassName="mx-auto mb-10 opacity-90"
          style={{ width: "192px", height: "auto" }}
          fallback={(alt) => (
            <Image
              src="/images/PayvergeLogo.png"
              alt={alt}
              width={384}
              height={125}
              priority
              style={{ width: "192px", height: "auto" }}
              className="mx-auto mb-10 opacity-90"
            />
          )}
        />
        <p className="text-label uppercase text-ink-500 mb-3">404</p>
        <h1 className="font-title text-display-md text-ink-950 mb-4">
          {copy.title}
        </h1>
        <p className="text-body text-ink-600 mb-8">{copy.body}</p>
        <div className="flex flex-col sm:flex-row gap-3 justify-center">
          <Link
            href={homeHref}
            className="inline-flex items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-brand-dark focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand-dark focus-visible:ring-offset-2 focus-visible:ring-offset-warm-50"
          >
            {copy.home}
          </Link>
          {brandLinks.contactEmail ? (
            <a
              href={`mailto:${brandLinks.contactEmail}`}
              className="inline-flex items-center justify-center rounded-full border border-ink-200 px-6 py-3 text-sm font-semibold text-ink-800 transition-colors hover:bg-ink-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ink-400 focus-visible:ring-offset-2 focus-visible:ring-offset-warm-50"
            >
              {copy.support}
            </a>
          ) : null}
        </div>
      </div>
    </main>
  );
}
