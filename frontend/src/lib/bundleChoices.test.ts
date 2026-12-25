import type { MenuItemOption } from "@/api/business";
import {
  bundleChoicesKey,
  bundleChoicesPayload,
  bundleDishesToChoose,
  bundleExtras,
  bundleNeedsChoice,
} from "./bundleChoices";

const option = (id: string, is_required: boolean, price_change = 0) =>
  ({ id, name: id, is_required, price_change }) as MenuItemOption;
const dishes = new Map([
  ["steak", { name: "Steak", options: [option("medium", true), option("sauce", false, 2)] }],
  ["fries", { name: "Fries", options: [option("mayo", false, 0.5)] }],
  ["coke", { name: "Coke", options: [] }],
]);
const byId = (id: string) => dishes.get(id);

it("asks once per unit, and not at all when no dish has options", () => {
  expect(
    bundleDishesToChoose(
      [
        { menu_item_id: "steak", quantity: 2 },
        { menu_item_id: "fries", quantity: 1 },
        { menu_item_id: "coke", quantity: 1 },
      ],
      byId,
    ).map(({ name, unit, units }) => [name, unit, units]),
  ).toEqual([
    ["Steak", 1, 2],
    ["Steak", 2, 2],
    ["Fries", 1, 1],
  ]);
  expect(
    bundleDishesToChoose([{ menu_item_id: "fries", quantity: 1 }], byId),
  ).toHaveLength(1);
  expect(
    bundleDishesToChoose([{ menu_item_id: "coke", quantity: 1 }], byId),
  ).toEqual([]);
});

it("knows a bundle in the cart that still needs a choice", () => {
  const refs = [{ menu_item_id: "steak", quantity: 2 }];
  const medium = {
    menuItemId: "steak",
    name: "Steak",
    options: [{ id: "medium", name: "Medium", price_change: 0 }],
  };
  expect(bundleNeedsChoice(refs, byId, undefined)).toBe(true);
  expect(bundleNeedsChoice(refs, byId, [medium])).toBe(true);
  expect(bundleNeedsChoice(refs, byId, [medium, medium])).toBe(false);
});

it("prices, compares and sends the choices", () => {
  const rare = { menuItemId: "steak", name: "Steak", options: [] };
  const sauced = {
    ...rare,
    options: [{ id: "sauce", name: "Sauce", price_change: 2 }],
  };
  expect(bundleExtras([rare, sauced, sauced])).toBe(4);
  expect(bundleChoicesKey([rare, sauced])).toBe(bundleChoicesKey([sauced, rare]));
  expect(bundleChoicesKey([rare])).toBe(bundleChoicesKey(undefined));
  expect(bundleChoicesKey([sauced])).not.toBe(bundleChoicesKey([rare]));
  // An empty list, never a missing field: the server then checks the choices.
  expect(bundleChoicesPayload(undefined)).toEqual([]);
});
