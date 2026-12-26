/** @jest-environment node */
/** A guest sees the name the operator gave this instance, not the upstream one. */
import {
  parseInstanceInfo,
  type InstanceInfo,
} from "@/lib/instance/instanceInfo";
import { guestTablePageMetadata } from "./guestTableMetadata";
import { storefrontMetadata } from "@/app/b/[customUrl]/storefrontRender";
import { guestPageTitle } from "@/i18n/guestPageTitle.server";
import TablePage from "@/app/t/[tableCode]/page";
import { GET as businessShim } from "@/app/business/[businessId]/route";
import StorefrontOgImage, { alt } from "@/app/b/[customUrl]/opengraph-image";

jest.mock("next/headers", () => ({
  cookies: async () => ({ get: () => undefined }),
  headers: async () => ({ get: () => null }),
}));
jest.mock("@/app/b/[customUrl]/BusinessPageClient", () => () => null);
jest.mock("@/components/customer/CustomerAuthShell", () => () => null);
jest.mock("next/dynamic", () => () => () => null);
jest.mock("next/og", () => ({
  ImageResponse: class {
    constructor(public mockCard: unknown) {}
  },
}));
jest.mock("@/lib/guest/requestGuestTable", () => ({
  requestGuestTable: async () => ({ kind: "found", businessName: "Casa Uno" }),
}));

let mockInstance: InstanceInfo | null = null;
jest.mock("@/lib/instance/serverInstance", () => ({
  getServerInstanceInfo: async () => mockInstance,
}));
let mockVenue: unknown = {};
jest.mock("@/lib/storefront/serverData", () => ({
  fetchStorefrontBusiness: async () => mockVenue,
}));

const VENUE = { business: { id: 1, name: "Casa Uno", custom_url: "uno" } };
const titles = async () => {
  const pages = [];
  for (const surface of ["table", "menu", "bill"] as const) {
    for (const businessName of ["Casa Uno", null]) {
      pages.push(
        await guestTablePageMetadata({ tableCode: "T1", surface, businessName }),
      );
    }
  }
  for (const venue of [VENUE, { business: null, reason: "not_found" }]) {
    mockVenue = venue;
    pages.push(await storefrontMetadata({ customUrl: "uno" }));
  }
  return pages;
};

const named = (fields: Record<string, unknown>) =>
  parseInstanceInfo({ registration_mode: "invite", features: {}, ...fields });

it("uses the product name of the instance", async () => {
  mockInstance = named({ product_name: "Bistro OS" });
  for (const page of await titles()) {
    expect(page.title).toMatch(/ \| Bistro OS$/);
    expect(JSON.stringify([page.title, page.description])).not.toContain(
      "Payverge",
    );
  }
  expect(await guestPageTitle("navigation", "menu")).toBe("Menu | Bistro OS");
});

it("uses it in the share card, the table's structured data and the old address's 404", async () => {
  mockInstance = named({ product_name: "Bistro OS" });
  const realFetch = global.fetch;
  global.fetch = jest.fn(async () => {
    throw new Error("offline");
  });
  try {
    for (const venue of [VENUE, { business: null, reason: "not_found" }]) {
      mockVenue = venue;
      const image = (await StorefrontOgImage({
        params: Promise.resolve({ customUrl: "uno" }),
      })) as unknown as { mockCard: unknown };
      const card = JSON.stringify(image.mockCard);
      expect(card).toContain("Bistro OS");
      expect(card + alt).not.toContain("Payverge");
    }

    const table = await TablePage({
      params: Promise.resolve({ tableCode: "T1" }),
    });
    const jsonLd = table.props.children[0].props.dangerouslySetInnerHTML.__html;
    expect(jsonLd).toContain("via Bistro OS");
    expect(jsonLd).not.toContain("Payverge");

    const missing = await businessShim(
      new Request("https://0.0.0.0:3000/business/gone"),
      { params: Promise.resolve({ businessId: "gone" }) },
    );
    expect(await missing.text()).toMatch(/ \| Bistro OS<\/title>/);
  } finally {
    global.fetch = realFetch;
  }
});

it("does not repeat a venue that is the whole site", async () => {
  mockInstance = named({ product_name: "Payverge", company_name: "Casa Uno" });
  mockVenue = VENUE;
  expect((await storefrontMetadata({ customUrl: "uno" })).title).toBe(
    "Casa Uno",
  );
  const menu = await guestTablePageMetadata({
    tableCode: "T1",
    surface: "menu",
    businessName: "Casa Uno",
  });
  expect(menu.title).toBe("Casa Uno – Menu");
});

it("changes nothing without a name", async () => {
  mockInstance = null;
  for (const page of await titles()) expect(page.title).toMatch(/ \| Payverge$/);
});
