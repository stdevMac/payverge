/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import MenuReviewEditor from "../MenuReviewEditor";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (
    key: string,
    _locale: string,
    params?: Record<string, string>,
  ) => (params?.name ? `${key}:${params.name}` : key),
}));
const mockImport = jest.fn();
const mockRegenerate = jest.fn();
jest.mock("@/api/business", () => ({
  importExtractedMenu: (...args: unknown[]) => mockImport(...args),
  regenerateMenuItemImage: (...args: unknown[]) => mockRegenerate(...args),
}));

const K = "aiMenuOnboarding.reviewEditor";
const dish = (name: string, extra = {}) => ({
  name,
  price: "10",
  description: "",
  category: "Mains",
  allergens: [] as string[],
  add_ons: [],
  ...extra,
});
const setup = () => {
  render(
    <MenuReviewEditor
      businessId={7}
      currency="USD"
      extractedMenu={{
        restaurant_name: "R",
        currency: "$",
        categories: [
          {
            name: "Mains",
            items: [
              dish("Soup"),
              dish("Buddha burger", {
                dietary_tags: ["vegan"],
                allergens: ["gluten"],
              }),
              dish("Steak"),
            ],
          },
        ],
      }}
      onImport={jest.fn()}
      onCancel={jest.fn()}
    />,
  );
  return userEvent.setup();
};
const photoButton = (name: string) =>
  screen.getByRole("button", { name: `${K}.generateAiImageFor:${name}` });

beforeEach(() => {
  jest.clearAllMocks();
  mockImport.mockResolvedValue({ requires_confirmation: false });
});

it("tells the photo generator what the dish may not show", async () => {
  mockRegenerate.mockResolvedValue({ url: "b.jpg", credit: "" });
  const user = setup();
  await user.click(photoButton("Buddha burger"));
  expect(mockRegenerate).toHaveBeenCalledWith(
    7,
    "Buddha burger",
    "",
    undefined,
    ["vegan", "gluten"],
  );
});

it("puts the photo on its own dish when another is deleted meanwhile", async () => {
  let finish: (result: unknown) => void = () => undefined;
  mockRegenerate.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const user = setup();
  await user.click(photoButton("Buddha burger"));
  await user.click(screen.getAllByRole("button", { name: `${K}.deleteItem` })[0]);
  await user.click(await screen.findByText(`${K}.deleteButton`));
  await act(async () => finish({ url: "burger.jpg", credit: "" }));

  await waitFor(() => expect(photoButton("Steak")).toBeEnabled());
  // The confirmation hides the rest of the page until it has faded out.
  await user.click(await screen.findByRole("button", { name: `${K}.import` }));
  await waitFor(() => expect(mockImport).toHaveBeenCalled());
  const [category] = mockImport.mock.calls[0][1];
  expect(
    category.items.map((i: { name: string; image: string }) => [i.name, i.image]),
  ).toEqual([
    ["Buddha burger", "burger.jpg"],
    ["Steak", ""],
  ]);
});
