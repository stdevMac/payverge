import { PLUGIN } from "@/constants/plugins";

/**
 * Operator marketplace payment order for the BA dinner wedge:
 * real card/checkout paths first (Mercado Pago lead), crypto selective / last.
 * Unknown payment plugins sort after known rails and before crypto.
 */
export const PAYMENT_PLUGIN_ORDER: readonly string[] = [
  PLUGIN.mercadopago,
  PLUGIN.paypal,
  PLUGIN.stripe,
  PLUGIN.usdcPayment,
  PLUGIN.crossChainPayment,
];

/** Countries where Mercado Pago takes payments; its form offers the same list. */
export const MERCADO_PAGO_COUNTRIES: readonly string[] = [
  "AR",
  "BR",
  "CL",
  "CO",
  "MX",
  "PE",
  "UY",
];

/** The venue address keeps its country as typed text, so names count too. */
const MERCADO_PAGO_COUNTRY_NAMES = new Map([
  ["argentina", "AR"],
  ["brasil", "BR"],
  ["brazil", "BR"],
  ["chile", "CL"],
  ["colombia", "CO"],
  ["mexico", "MX"],
  ["peru", "PE"],
  ["uruguay", "UY"],
]);

/** The Mercado Pago country code for an ISO code or a country name, or null. */
export function mercadoPagoCountryCode(country?: string | null): string | null {
  const text = (country ?? "").trim();
  const code = text.toUpperCase();
  if (MERCADO_PAGO_COUNTRIES.includes(code)) return code;
  const name = text
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();
  return MERCADO_PAGO_COUNTRY_NAMES.get(name) ?? null;
}

export function isMercadoPagoCountry(country?: string | null): boolean {
  return mercadoPagoCountryCode(country) !== null;
}

/**
 * The card provider to suggest first, out of the ones this server offers.
 * Mercado Pago is only ever suggested where it works, so an unknown country
 * gets Stripe (or PayPal), and null means there is nothing sensible to suggest.
 */
export function recommendedCardProvider(
  offered: string[],
  country?: string,
): string | null {
  const preference = isMercadoPagoCountry(country)
    ? [PLUGIN.mercadopago, PLUGIN.stripe, PLUGIN.paypal]
    : [PLUGIN.stripe, PLUGIN.paypal];
  return preference.find((name) => offered.includes(name)) ?? null;
}

const CRYPTO_PAYMENT_NAMES = new Set<string>([
  PLUGIN.usdcPayment,
  PLUGIN.crossChainPayment,
]);

const CARD_PAYMENT_NAMES = new Set<string>([
  PLUGIN.mercadopago,
  PLUGIN.paypal,
  PLUGIN.stripe,
]);

export function isCryptoPaymentPlugin(name: string): boolean {
  return CRYPTO_PAYMENT_NAMES.has(name);
}

export function isCardPaymentPlugin(name: string): boolean {
  return CARD_PAYMENT_NAMES.has(name);
}

/** Same rails, for venues Mercado Pago does not serve. */
const PAYMENT_ORDER_ELSEWHERE: readonly string[] = [
  PLUGIN.stripe,
  PLUGIN.paypal,
  PLUGIN.mercadopago,
  PLUGIN.usdcPayment,
  PLUGIN.crossChainPayment,
];

/** Leave `country` out to get the default (Mercado Pago first) order. */
export function paymentPluginRank(name: string, country?: string): number {
  const order =
    country === undefined || isMercadoPagoCountry(country)
      ? PAYMENT_PLUGIN_ORDER
      : PAYMENT_ORDER_ELSEWHERE;
  const index = order.indexOf(name);
  return index === -1 ? order.length : index;
}

type SortablePlugin = {
  name: string;
  category: string;
  display_name: string;
  coming_soon?: boolean;
};

/**
 * Within a category: live plugins first, Coming Soon last; payment rails follow
 * PAYMENT_PLUGIN_ORDER so Mercado Pago leads where it works, and crypto never
 * door-leads.
 */
export function sortPluginsForOperatorMarketplace<T extends SortablePlugin>(
  plugins: T[],
  country?: string,
): T[] {
  return [...plugins].sort((a, b) => {
    const aSoon = Boolean(a.coming_soon);
    const bSoon = Boolean(b.coming_soon);
    if (aSoon !== bSoon) return aSoon ? 1 : -1;

    if (a.category === "payment" && b.category === "payment") {
      const rankDiff =
        paymentPluginRank(a.name, country) - paymentPluginRank(b.name, country);
      if (rankDiff !== 0) return rankDiff;
    }

    return a.display_name.localeCompare(b.display_name);
  });
}
