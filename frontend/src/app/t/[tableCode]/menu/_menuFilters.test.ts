import fs from "fs";
import path from "path";

import {
  bundleMatchesFilters,
  dishMatchesFilters,
  menuFiltersFor,
} from "./_menuFilters";

const vegan = { dietary_tags: ["vegan"] };
const vegetarian = { dietary_tags: ["vegetarian"] };
const veganGlutenFree = { dietary_tags: ["vegan", "gluten-free"] };
const filters = (...ids: string[]) => new Set(ids);

describe("menuFiltersFor", () => {
  it("offers only diets and allergens the menu declares", () => {
    expect(
      menuFiltersFor([
        { dietary_tags: ["vegan", "spicy"], allergens: ["nuts"] },
        { dietary_tags: null, allergens: ["nuts", "milk"] },
      ]),
    ).toEqual({
      diets: ["vegan"],
      allergens: ["without:nuts", "without:milk"],
    });
    expect(menuFiltersFor([{}])).toEqual({ diets: [], allergens: [] });
  });
});

describe("dishMatchesFilters", () => {
  it("needs every chosen diet at once", () => {
    const both = filters("vegan", "gluten-free");
    expect(dishMatchesFilters(veganGlutenFree, both)).toBe(true);
    expect(dishMatchesFilters(vegan, both)).toBe(false);
  });

  it("counts a vegan dish as vegetarian, not the other way round", () => {
    expect(dishMatchesFilters(vegan, filters("vegetarian"))).toBe(true);
    expect(dishMatchesFilters(vegetarian, filters("vegan"))).toBe(false);
  });

  it("hides dishes with a chosen allergen, next to a diet", () => {
    const chosen = filters("vegan", "without:nuts");
    expect(dishMatchesFilters(vegan, chosen)).toBe(true);
    expect(dishMatchesFilters({ ...vegan, allergens: ["nuts"] }, chosen)).toBe(
      false,
    );
  });
});

describe("bundleMatchesFilters", () => {
  it("shows a bundle only when every component passes", () => {
    expect(bundleMatchesFilters([vegan, veganGlutenFree], filters("vegan"))).toBe(true);
    expect(bundleMatchesFilters([vegan, vegetarian], filters("vegan"))).toBe(false);
    expect(bundleMatchesFilters([vegan, vegetarian], filters("vegetarian"))).toBe(true);
    expect(
      bundleMatchesFilters([vegan, { allergens: ["nuts"] }], filters("without:nuts")),
    ).toBe(false);
  });

  it("does not vouch for a component it cannot resolve", () => {
    expect(bundleMatchesFilters([vegan, undefined], filters("vegan"))).toBe(false);
    expect(bundleMatchesFilters([], filters("vegan"))).toBe(false);
  });

  it("shows everything without a filter", () => {
    expect(bundleMatchesFilters([undefined], filters())).toBe(true);
  });

  it("gets the tags from the menu lookup", () => {
    const source = fs.readFileSync(path.resolve(__dirname, "page.tsx"), "utf8");
    expect(source).toMatch(
      /byId\.set\(item\.id, \{[\s\S]{0,700}?dietary_tags: item\.dietary_tags/,
    );
    expect(source).toContain("bundleMatchesFilters(");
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
