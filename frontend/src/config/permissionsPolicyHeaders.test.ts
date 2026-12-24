import fs from "node:fs";
import path from "node:path";

import { permissionsPolicyHeaders } from "./permissionsPolicyHeaders.cjs";

// The matcher Next uses for header sources; it ships without types.
const { pathToRegexp } = jest.requireActual<{
  pathToRegexp: (source: string) => RegExp;
}>("next/dist/compiled/path-to-regexp");

/** The value Next sends: the last matching rule wins. */
function policyFor(pathname: string): string | undefined {
  return permissionsPolicyHeaders()
    .filter(({ source }) => pathToRegexp(source).test(pathname))
    .at(-1)?.headers[0]?.value;
}

describe("Permissions-Policy", () => {
  it.each([
    "/scan",
    "/es/scan",
    "/es-ar/scan",
    "/space-scan/tok_123",
  ])("allows the camera for our own origin on %s", (pathname) => {
    expect(policyFor(pathname)).toBe(
      "camera=(self), microphone=(), geolocation=()",
    );
  });

  it.each(["/", "/dashboard", "/t/ABC123", "/b/casa-lola", "/scanner", "/b/scan"])(
    "keeps the camera off on %s",
    (pathname) => {
      expect(policyFor(pathname)).toBe(
        "camera=(), microphone=(), geolocation=()",
      );
    },
  );

  it("is the only Permissions-Policy source in next.config", () => {
    const source = fs.readFileSync(
      path.join(process.cwd(), "next.config.mjs"),
      "utf8",
    );
    expect(source).toContain("...permissionsPolicyHeaders()");
    expect(source).not.toContain('"Permissions-Policy"');
  });
});
