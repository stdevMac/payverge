/** @jest-environment node */
import { getNotFoundCopy } from "../notFoundPage.server";

const mockHeaders = new Map<string, string>();
const mockCookies = new Map<string, string>();

jest.mock("next/headers", () => ({
  headers: async () => ({ get: (name: string) => mockHeaders.get(name) ?? null }),
  cookies: async () => ({
    get: (name: string) =>
      mockCookies.has(name) ? { name, value: mockCookies.get(name) } : undefined,
  }),
}));

beforeEach(() => {
  mockHeaders.clear();
  mockCookies.clear();
  // What proxy.ts says of an address it does not know.
  mockHeaders.set("x-payverge-locale", "en");
});

const locale = async (kind: "page" | "table" = "page") =>
  (await getNotFoundCopy(kind)).locale;

it("speaks the language the guest chose on the storefront", async () => {
  mockCookies.set("payverge_guest_locale", "de");
  mockHeaders.set("accept-language", "fr");
  expect(await locale()).toBe("de");
});

it("follows the browser of a first-time visitor", async () => {
  mockHeaders.set("accept-language", "ar,en;q=0.5");
  expect(await locale()).toBe("ar");
});

it("keeps English for an operator who chose it", async () => {
  mockCookies.set("payverge_locale", "en");
  mockCookies.set("payverge_guest_locale", "de");
  expect(await locale()).toBe("en");
});

it("asks the guest's choice before a Spanish browser", async () => {
  mockHeaders.set("x-payverge-locale", "es");
  mockHeaders.set("x-payverge-locale-in-url", "0");
  mockHeaders.set("accept-language", "es");
  expect(await locale()).toBe("es");
  mockCookies.set("payverge_guest_locale", "de");
  expect(await locale()).toBe("de");
  mockCookies.set("payverge_locale", "es");
  expect(await locale()).toBe("es");
});

it("keeps the language of the address", async () => {
  mockHeaders.set("x-payverge-locale", "es");
  mockCookies.set("payverge_guest_locale", "de");
  expect(await locale()).toBe("es");
});
