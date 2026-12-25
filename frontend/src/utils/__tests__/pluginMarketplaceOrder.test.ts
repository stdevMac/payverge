import {
  PAYMENT_PLUGIN_ORDER,
  isCardPaymentPlugin,
  isCryptoPaymentPlugin,
  mercadoPagoCountryCode,
  recommendedCardProvider,
  sortPluginsForOperatorMarketplace,
} from "@/utils/pluginMarketplaceOrder";
import { PLUGIN } from "@/constants/plugins";

describe("sortPluginsForOperatorMarketplace", () => {
  it("puts Mercado Pago before Stripe/PayPal and crypto last", () => {
    const sorted = sortPluginsForOperatorMarketplace([
      {
        name: PLUGIN.crossChainPayment,
        category: "payment",
        display_name: "Any Token Payment",
      },
      {
        name: PLUGIN.usdcPayment,
        category: "payment",
        display_name: "USDC Payment",
      },
      {
        name: PLUGIN.stripe,
        category: "payment",
        display_name: "Stripe",
      },
      {
        name: PLUGIN.mercadopago,
        category: "payment",
        display_name: "Mercado Pago",
      },
      {
        name: PLUGIN.paypal,
        category: "payment",
        display_name: "PayPal",
      },
    ]);

    expect(sorted.map((p) => p.name)).toEqual([...PAYMENT_PLUGIN_ORDER]);
  });

  it("classifies card processors separately from crypto rails", () => {
    expect(isCardPaymentPlugin(PLUGIN.mercadopago)).toBe(true);
    expect(isCardPaymentPlugin(PLUGIN.stripe)).toBe(true);
    expect(isCardPaymentPlugin(PLUGIN.paypal)).toBe(true);
    expect(isCardPaymentPlugin(PLUGIN.usdcPayment)).toBe(false);
    expect(isCryptoPaymentPlugin(PLUGIN.usdcPayment)).toBe(true);
    expect(isCryptoPaymentPlugin(PLUGIN.mercadopago)).toBe(false);
  });

  it("keeps Coming Soon plugins after live ones in the same category", () => {
    const sorted = sortPluginsForOperatorMarketplace([
      {
        name: "quickbooks",
        category: "integration",
        display_name: "QuickBooks",
        coming_soon: true,
      },
      {
        name: PLUGIN.telegram,
        category: "integration",
        display_name: "Telegram",
        coming_soon: false,
      },
    ]);

    expect(sorted.map((p) => p.name)).toEqual([
      PLUGIN.telegram,
      "quickbooks",
    ]);
  });
});

describe("recommendedCardProvider", () => {
  const all = [
    PLUGIN.usdcPayment,
    PLUGIN.mercadopago,
    PLUGIN.paypal,
    PLUGIN.stripe,
  ];

  it.each(["AR", "BR", "CL", "CO", "MX", "PE", "UY", " ar "])(
    "suggests Mercado Pago in %s",
    (country) => {
      expect(recommendedCardProvider(all, country)).toBe(PLUGIN.mercadopago);
    },
  );

  it.each(["US", "ES", "BO", "", undefined])(
    "suggests Stripe for %s",
    (country) => {
      expect(recommendedCardProvider(all, country)).toBe(PLUGIN.stripe);
    },
  );

  it.each([
    ["Argentina", "AR"],
    ["  méxico ", "MX"],
    ["Brasil", "BR"],
    ["Perú", "PE"],
    ["uy", "UY"],
  ])("reads the typed country %s as %s", (typed, code) => {
    expect(mercadoPagoCountryCode(typed)).toBe(code);
    expect(recommendedCardProvider(all, typed)).toBe(PLUGIN.mercadopago);
  });

  it.each(["Spain", "constructor", "", null, undefined])(
    "has no Mercado Pago code for %s",
    (typed) => expect(mercadoPagoCountryCode(typed)).toBeNull(),
  );

  it("only suggests what the server offers", () => {
    expect(recommendedCardProvider([PLUGIN.stripe], "AR")).toBe(PLUGIN.stripe);
    expect(
      recommendedCardProvider([PLUGIN.paypal, PLUGIN.mercadopago], "US"),
    ).toBe(PLUGIN.paypal);
    expect(recommendedCardProvider([PLUGIN.mercadopago], "US")).toBeNull();
    expect(recommendedCardProvider([PLUGIN.usdcPayment], "AR")).toBeNull();
    expect(recommendedCardProvider([], "US")).toBeNull();
  });
});

describe("payment order by country", () => {
  const cards = [PLUGIN.mercadopago, PLUGIN.paypal, PLUGIN.usdcPayment, PLUGIN.stripe].map(
    (name) => ({ name, category: "payment", display_name: name }),
  );
  const order = (country?: string) =>
    sortPluginsForOperatorMarketplace(cards, country).map((p) => p.name);

  it("keeps Mercado Pago first where it works", () => {
    expect(order("AR")[0]).toBe(PLUGIN.mercadopago);
  });

  it("puts it after Stripe and PayPal elsewhere, still before crypto", () => {
    expect(order("US")).toEqual([
      PLUGIN.stripe,
      PLUGIN.paypal,
      PLUGIN.mercadopago,
      PLUGIN.usdcPayment,
    ]);
  });
});
