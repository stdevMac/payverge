import tailwindConfig from "../../tailwind.config";

it("renders font-serif in the brand serif, not the browser default", () => {
  const fonts = tailwindConfig.theme?.extend?.fontFamily as Record<
    string,
    string[]
  >;
  expect(fonts.serif).toEqual(fonts.title);
});
