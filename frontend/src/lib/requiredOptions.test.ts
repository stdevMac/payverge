import { asDollars } from "@/types/money";
import { missingRequiredOptions, requiredOptionsNotInCart } from "./requiredOptions";

const option = (id: string, is_required: boolean) => ({
  id,
  name: id,
  price_change: asDollars(0),
  is_required,
});

it("names the required options that are not chosen", () => {
  const options = [option("Size", true), option("Egg", false)];
  expect(missingRequiredOptions(options, () => false)).toEqual(["Size"]);
  expect(missingRequiredOptions(options, (o) => o.id === "Size")).toEqual([]);
  expect(missingRequiredOptions(null, () => false)).toEqual([]);
});

it("reads the choice of a cart line from its add-ons", () => {
  const options = [option("Size", true)];
  expect(requiredOptionsNotInCart(options, undefined)).toEqual(["Size"]);
  expect(
    requiredOptionsNotInCart(options, [{ id: "Size", name: "Size" }]),
  ).toEqual([]);
});

it("knows the choice again after the guest changed the language", () => {
  const options = [{ ...option("o1", true), name: "Größe" }];
  expect(requiredOptionsNotInCart(options, [{ id: "o1", name: "Size" }])).toEqual([]);
  expect(requiredOptionsNotInCart(options, [{ id: "o2", name: "Größe" }])).toEqual(["Größe"]);
});
