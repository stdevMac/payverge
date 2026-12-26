/** @jest-environment jsdom */
import React from "react";
import { readFileSync } from "fs";
import { join } from "path";
import { render, screen } from "@testing-library/react";
import { renderToStaticMarkup } from "react-dom/server";
import {
  parseInstanceInfo,
  type InstanceInfo,
} from "@/lib/instance/instanceInfo";
import NotFound, { generateMetadata } from "./not-found";
import TableNotFound, {
  generateMetadata as tableMetadata,
} from "./t/[tableCode]/not-found";
import MenuNotFound from "./t/[tableCode]/menu/not-found";
import VenueNotFound, {
  generateMetadata as venueMetadata,
} from "./b/[customUrl]/not-found";

jest.mock("next/image", () => ({
  __esModule: true,
  default: (props: { alt: string }) => (
    // eslint-disable-next-line @next/next/no-img-element
    <img alt={props.alt} />
  ),
}));

jest.mock("next/link", () => ({
  __esModule: true,
  default: ({
    children,
    href,
  }: {
    children: React.ReactNode;
    href: string;
  }) => <a href={href}>{children}</a>,
}));

const mockHeaders = new Map<string, string>();
const mockCookies = new Map<string, string>();
jest.mock("next/headers", () => ({
  headers: async () => ({ get: (name: string) => mockHeaders.get(name) ?? null }),
  cookies: async () => ({
    get: (name: string) =>
      mockCookies.has(name) ? { value: mockCookies.get(name) } : undefined,
  }),
}));

let mockInstance: InstanceInfo | null = null;
jest.mock("@/lib/instance/serverInstance", () => ({
  getServerInstanceInfo: async () => mockInstance,
}));

beforeEach(() => {
  mockHeaders.clear();
  mockCookies.clear();
  mockInstance = null;
});

const FOCUSABLE_MAIN_SKIP_TARGET =
  /<main[\s\S]{0,240}id="main-content"[\s\S]{0,120}tabIndex=\{-1\}/;

describe("root not-found skip-link target", () => {
  it("declares a focusable main skip target in not-found.tsx or NotFoundClient", () => {
    const source = [
      readFileSync(join(__dirname, "not-found.tsx"), "utf8"),
      readFileSync(join(__dirname, "NotFoundClient.tsx"), "utf8"),
    ].join("\n");
    expect(source).toMatch(FOCUSABLE_MAIN_SKIP_TARGET);
  });

  it("renders one main landmark at #main-content that can receive skip focus", async () => {
    render(await NotFound());

    const main = screen.getByRole("main");
    expect(main).toHaveAttribute("id", "main-content");
    expect(main).toHaveAttribute("tabindex", "-1");
    expect(screen.getByRole("heading", { name: "Page not found" })).toBe(
      main.querySelector("h1"),
    );
    expect(document.querySelectorAll("main#main-content")).toHaveLength(1);
  });
});

describe("the language of the 404 pages", () => {
  const FRENCH = "Page introuvable";

  it("is in the first HTML, with a title in the same language", async () => {
    mockHeaders.set("x-payverge-locale", "fr");
    const html = renderToStaticMarkup(await NotFound());
    expect(html).toContain(FRENCH);
    expect(html).toContain('lang="fr"');
    expect((await generateMetadata()).title).toBe(`${FRENCH} — Payverge`);
  });

  // proxy.ts knows only en, es and es-AR for an address outside the guest pages.
  it("follows the browser when nobody chose a language", async () => {
    mockHeaders.set("x-payverge-locale", "en");
    mockHeaders.set("accept-language", "fr-FR,fr;q=0.9");
    expect(renderToStaticMarkup(await NotFound())).toContain(FRENCH);

    mockCookies.set("payverge_locale", "en");
    expect(renderToStaticMarkup(await NotFound())).toContain("Page not found");
  });

  it("keeps the Spanish texts, and writes Arabic from right to left", async () => {
    mockHeaders.set("x-payverge-locale", "es-ar");
    expect(renderToStaticMarkup(await NotFound())).toContain("que buscás");
    mockHeaders.set("x-payverge-locale", "ar");
    expect(renderToStaticMarkup(await NotFound())).toContain('dir="rtl"');
  });

  it("speaks about the table under /t and about the venue under /b", async () => {
    mockHeaders.set("x-payverge-locale", "fr");
    const table = "Nous n'avons pas trouvé cette table";
    for (const page of [await TableNotFound(), await MenuNotFound()]) {
      const { unmount } = render(page);
      expect(screen.getByRole("heading")).toHaveTextContent(table);
      unmount();
    }
    expect((await tableMetadata()).title).toBe(`${table} | Payverge`);

    render(await VenueNotFound());
    const venue = "Cette page n'est pas disponible pour le moment";
    expect(screen.getByRole("heading")).toHaveTextContent(venue);
    expect((await venueMetadata()).title).toBe(`${venue} | Payverge`);
  });

  it("carries the instance's own name in the titles", async () => {
    mockInstance = parseInstanceInfo({
      product_name: "Bistro OS",
      registration_mode: "invite",
      features: {},
    });
    for (const metadata of [generateMetadata, tableMetadata, venueMetadata]) {
      const { title, openGraph } = await metadata();
      expect(title).toMatch(/ [|—] Bistro OS$/);
      expect(openGraph?.siteName).toBe("Bistro OS");
    }
  });
});
