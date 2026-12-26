import { nameInitial } from "./nameInitial";
import { buildOgCardModel } from "./storefront/ogImageData";

it.each([
  ["🍕 Pizza Lab", "🍕"],
  [" ñandú", "Ñ"],
  ["", ""],
  [undefined, ""],
])("takes a whole character as the initial of %p", (name, initial) => {
  expect(nameInitial(name)).toBe(initial);
});

it("gives the share image a valid initial", () => {
  const model = buildOgCardModel({
    business: { name: "🍕 Pizza Lab" } as never,
    customUrl: "pizza",
    baseUrl: "https://example.test",
    siteName: "Site",
  });
  expect(model.initial).toBe("🍕");
});
