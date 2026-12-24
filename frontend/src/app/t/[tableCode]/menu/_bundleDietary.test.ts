import fs from "fs";
import path from "path";

import { bundleMatchesDietary } from "./_bundleDietary";

const vegan = { dietary_tags: ["vegan", "vegetarian"] };
const vegetarian = { dietary_tags: ["vegetarian"] };

describe("bundle dietary filter", () => {
  it("shows a bundle only when every component carries the tag", () => {
    expect(bundleMatchesDietary([vegan, vegan], ["vegan"])).toBe(true);
    expect(bundleMatchesDietary([vegan, vegetarian], ["vegan"])).toBe(false);
    expect(bundleMatchesDietary([vegan, {}], ["vegan"])).toBe(false);
  });

  it("does not vouch for a component it cannot resolve", () => {
    expect(bundleMatchesDietary([vegan, undefined], ["vegan"])).toBe(false);
    expect(bundleMatchesDietary([], ["vegan"])).toBe(false);
  });

  it("shows everything without a filter", () => {
    expect(bundleMatchesDietary([undefined], [])).toBe(true);
  });

  it("gets the tags from the menu lookup", () => {
    const source = fs.readFileSync(path.resolve(__dirname, "page.tsx"), "utf8");
    expect(source).toMatch(
      /byId\.set\(item\.id, \{[\s\S]{0,700}?dietary_tags: item\.dietary_tags/,
    );
    expect(source).toContain("bundleMatchesDietary(");
  });
});

describe("menu refresh", () => {
  it("does not drop a known bill because its lookup failed", () => {
    const source = fs.readFileSync(path.resolve(__dirname, "page.tsx"), "utf8");
    expect(source).toContain(
      "setCurrentBill(billResponse.value.bill ? billResponse.value : null);",
    );
    expect(source).not.toMatch(
      /billResponse\.value : null\);\s*\} else \{\s*setCurrentBill\(null\)/,
    );
  });
});
