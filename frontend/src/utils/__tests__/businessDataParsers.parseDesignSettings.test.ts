import { parseDesignSettings } from "../businessDataParsers";

it("reads a stored layout that does not exist as centered", () => {
  expect(parseDesignSettings({ hero_layout: "immersive" }).hero_layout).toBe(
    "centered",
  );
  expect(parseDesignSettings({ hero_layout: "split-right" }).hero_layout).toBe(
    "split-right",
  );
});
