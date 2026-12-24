"use client";

import React, { useState } from "react";
import { recommendedCardProvider } from "@/utils/pluginMarketplaceOrder";
import { btnSecondary } from "@/components/ui/buttonStyles";

export interface CardProvider {
  name: string;
  label: string;
}

interface PaymentChooserProps {
  /** Card providers this server offers; null while the catalog is unknown. */
  cardProviders: CardProvider[] | null;
  country?: string;
  /** Crypto is switched on for this server. */
  cryptoAvailable: boolean;
  hasSettlementAddress: boolean;
  t: (key: string, params?: Record<string, string | number>) => string;
  onNavigateToTab: (tab: string) => void;
}

function Option({
  title,
  body,
  children,
}: {
  title: string;
  body?: string;
  children?: React.ReactNode;
}) {
  return (
    <div className="py-3 first:pt-0 last:pb-0">
      <p className="text-sm font-medium text-ink-900">{title}</p>
      {body ? (
        <p className="mt-0.5 text-sm leading-5 text-ink-600">{body}</p>
      ) : null}
      {children ? <div className="mt-2">{children}</div> : null}
    </div>
  );
}

/** Cash first, then the card provider that fits the venue, USDC behind "More options". */
export default function PaymentChooser({
  cardProviders,
  country,
  cryptoAvailable,
  hasSettlementAddress,
  t,
  onNavigateToTab,
}: PaymentChooserProps) {
  const [moreOpen, setMoreOpen] = useState(false);
  const recommendedName = cardProviders
    ? recommendedCardProvider(
        cardProviders.map((provider) => provider.name),
        country,
      )
    : null;
  const recommended = cardProviders?.find(
    (provider) => provider.name === recommendedName,
  );
  const action = (label: string, tab: string) => (
    <button
      type="button"
      onClick={() => onNavigateToTab(tab)}
      className={btnSecondary}
    >
      {label}
    </button>
  );

  return (
    <div className="mb-2 ml-2 mr-2 mt-1 divide-y divide-warm-200 rounded-xl border border-warm-200 bg-warm-50/60 p-4 sm:ml-10">
      <Option
        title={t("paymentChooser.cashTitle")}
        body={t("paymentChooser.cashBody")}
      >
        {action(t("paymentChooser.cashCta"), "bills")}
      </Option>

      {cardProviders?.length === 0 ? (
        <Option title={t("paymentChooser.cardsOff")} />
      ) : recommended ? (
        <Option
          title={t("paymentChooser.providerTitle", {
            provider: recommended.label,
          })}
          body={t("paymentChooser.providerBody", {
            provider: recommended.label,
          })}
        >
          {action(
            t("paymentChooser.providerCta", { provider: recommended.label }),
            `plugins?plugin=${recommended.name}`,
          )}
        </Option>
      ) : (
        <Option title={t("paymentChooser.cardsTitle")}>
          {action(t("paymentChooser.cardsCta"), "plugins")}
        </Option>
      )}

      {cryptoAvailable ? (
        <div className="py-3 last:pb-0">
          <button
            type="button"
            aria-expanded={moreOpen}
            onClick={() => setMoreOpen((open) => !open)}
            className="inline-flex min-h-11 items-center rounded-md text-sm font-medium text-brand hover:text-brand-dark focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand"
          >
            {t("paymentChooser.moreOptions")}
          </button>
          {moreOpen ? (
            <Option
              title={t("paymentChooser.walletTitle")}
              body={t(
                hasSettlementAddress
                  ? "paymentChooser.walletEnable"
                  : "paymentChooser.walletBody",
              )}
            >
              {hasSettlementAddress
                ? action(
                    t("paymentChooser.walletEnableCta"),
                    "plugins?plugin=usdc_payment",
                  )
                : action(
                    t("paymentChooser.walletCta"),
                    "settings?section=payments",
                  )}
            </Option>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
