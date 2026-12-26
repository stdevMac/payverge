/** Surface a predefined provider belongs to (#829). */
type ProviderKind = "delivery" | "reservation";

export interface ProviderCatalogItem {
  key: string;
  name: string;
  iconPath: string;
  kind: ProviderKind;
  /** Domains (and their subdomains) its links may use, as in external_partner_catalog.go. */
  hosts: string[];
}

export const PROVIDER_CATALOG: ProviderCatalogItem[] = [
  {
    key: "talabat",
    name: "Talabat",
    iconPath: "/images/provider-icons/talabat.svg",
    kind: "delivery",
    hosts: ["talabat.com"],
  },
  {
    key: "careem",
    name: "Careem",
    iconPath: "/images/provider-icons/careem.svg",
    kind: "delivery",
    hosts: ["careem.com"],
  },
  {
    key: "deliveroo",
    name: "Deliveroo",
    iconPath: "/images/provider-icons/deliveroo.svg",
    kind: "delivery",
    hosts: [
      "deliveroo.com",
      "deliveroo.co.uk",
      "deliveroo.ae",
      "deliveroo.fr",
      "deliveroo.be",
      "deliveroo.ie",
      "deliveroo.it",
      "deliveroo.nl",
      "deliveroo.es",
      "deliveroo.de",
      "deliveroo.hk",
      "deliveroo.com.sg",
      "deliveroo.com.kw",
      "deliveroo.com.qa",
      "deliveroo.com.au",
    ],
  },
  {
    key: "ubereats",
    name: "Uber Eats",
    iconPath: "/images/provider-icons/ubereats.svg",
    kind: "delivery",
    hosts: ["ubereats.com", "uber.com"],
  },
  {
    key: "doordash",
    name: "DoorDash",
    iconPath: "/images/provider-icons/doordash.svg",
    kind: "delivery",
    hosts: ["doordash.com"],
  },
  {
    key: "zomato",
    name: "Zomato",
    iconPath: "/images/provider-icons/zomato.svg",
    kind: "delivery",
    hosts: ["zomato.com"],
  },
  {
    key: "pedidosya",
    name: "PedidosYa",
    iconPath: "/images/provider-icons/pedidosya.svg",
    kind: "delivery",
    hosts: [
      "pedidosya.com",
      "pedidosya.com.ar",
      "pedidosya.com.uy",
      "pedidosya.cl",
      "pedidosya.com.bo",
      "pedidosya.com.py",
      "pedidosya.com.pe",
      "pedidosya.com.ec",
      "pedidosya.com.ve",
      "pedidosya.com.do",
    ],
  },
  {
    key: "rappi",
    name: "Rappi",
    iconPath: "/images/provider-icons/rappi.svg",
    kind: "delivery",
    hosts: [
      "rappi.com",
      "rappi.com.ar",
      "rappi.com.br",
      "rappi.cl",
      "rappi.com.co",
      "rappi.com.mx",
      "rappi.com.pe",
      "rappi.pe",
      "rappi.com.ec",
      "rappi.com.uy",
      "rappi.co.cr",
    ],
  },
  {
    key: "opentable",
    name: "OpenTable",
    iconPath: "/images/provider-icons/opentable.svg",
    kind: "reservation",
    hosts: [
      "opentable.com",
      "opentable.co.uk",
      "opentable.de",
      "opentable.ca",
      "opentable.com.au",
      "opentable.jp",
      "opentable.com.mx",
      "opentable.ie",
      "opentable.nl",
      "opentable.es",
      "opentable.it",
    ],
  },
  {
    key: "resy",
    name: "Resy",
    iconPath: "/images/provider-icons/resy.svg",
    kind: "reservation",
    hosts: ["resy.com"],
  },
];

/**
 * True for a branded link the storefront hides: the provider's own home page
 * (https://www.opentable.com) or a demo-seed placeholder whose path ends in
 * "-demo" ("/r/acme-demo", not "/r/demo-kitchen"). Rows with a custom icon are
 * never placeholders; their address is often a whole site.
 */
export const isProviderPlaceholderUrl = (
  providerKey: string | undefined,
  url: string,
): boolean => {
  if (!providerKey) return false;
  try {
    const { hostname, pathname } = new URL(url);
    if (/-demo($|\/)/i.test(pathname)) return true;
    const hosts =
      PROVIDER_CATALOG.find((provider) => provider.key === providerKey)
        ?.hosts ?? [];
    return pathname === "/" && hosts.includes(hostname.replace(/^www\./, ""));
  } catch {
    return false;
  }
};

/**
 * Couriers only — the delivery partner picker must not offer reservation
 * platforms like OpenTable/Resy (#829).
 */
export const DELIVERY_PROVIDER_CATALOG: ProviderCatalogItem[] =
  PROVIDER_CATALOG.filter((provider) => provider.kind === "delivery");

/** Reservation booking platforms, used by reservation settings. */
export const RESERVATION_PROVIDER_CATALOG: ProviderCatalogItem[] =
  PROVIDER_CATALOG.filter((provider) => provider.kind === "reservation");

export const PROVIDER_CATALOG_BY_KEY = PROVIDER_CATALOG.reduce<Record<string, ProviderCatalogItem>>(
  (acc, provider) => {
    acc[provider.key] = provider;
    return acc;
  },
  {},
);
