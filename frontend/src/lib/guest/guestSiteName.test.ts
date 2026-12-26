/** @jest-environment node */
/** A guest sees the name the operator gave this instance, not the upstream one. */
import {
  parseInstanceInfo,
  type InstanceInfo,
} from "@/lib/instance/instanceInfo";
import { guestTablePageMetadata } from "./guestTableMetadata";
import { storefrontMetadata } from "@/app/b/[customUrl]/storefrontRender";
import { guestPageTitle } from "@/i18n/guestPageTitle.server";

jest.mock("next/headers", () => ({
  cookies: async () => ({ get: () => undefined }),
  headers: async () => ({ get: () => null }),
}));
jest.mock("@/app/b/[customUrl]/BusinessPageClient", () => () => null);
jest.mock("@/components/customer/CustomerAuthShell", () => () => null);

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
