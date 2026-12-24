/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ExtractedMenu } from "@/api/business";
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
jest.mock("@/api/business", () => ({
  importExtractedMenu: (...args: unknown[]) => mockImport(...args),
  regenerateMenuItemImage: jest.fn(),
}));

const menuWith = (price: string): ExtractedMenu => ({
  restaurant_name: "R",
  currency: "$",
  categories: [
    {
      name: "Mains",
      items: [
        {
          name: "Soup",
          price,
          description: "",
          category: "Mains",
          allergens: [],
          add_ons: [],
        },
      ],
    },
  ],
});

const K = "aiMenuOnboarding.reviewEditor";
const priceField = (name = "Soup") =>
  screen.getByRole("textbox", { name: `${K}.itemPriceAria:${name}` });
const importButton = () => screen.getByRole("button", { name: `${K}.import` });
const importedItems = () => mockImport.mock.calls[0][1][0].items;

async function setup(price: string, currency = "ARS") {
  render(
    <MenuReviewEditor
      businessId={7}
      extractedMenu={menuWith(price)}
      currency={currency}
      onImport={jest.fn()}
      onCancel={jest.fn()}
    />,
  );
  const user = userEvent.setup();
  // The accordion takes the first focus that enters it.
  await user.click(priceField());
  return user;
}

beforeEach(() => {
  jest.clearAllMocks();
  mockImport.mockResolvedValue({ requires_confirmation: false });
});

it.each([
  ["12.50", 12.5],
  ["12,50", 12.5],
  ["0.75", 0.75],
])("keeps %p while typing it and imports %p", async (typed, value) => {
  const user = await setup("10");
  await user.clear(priceField());
  await user.type(priceField(), typed);
  expect(priceField()).toHaveValue(typed);
  await user.click(importButton());
  await waitFor(() => expect(mockImport).toHaveBeenCalled());
  expect(importedItems()[0]).toMatchObject({ price: value, currency: "ARS" });
});

it("types a decimal price on an added item", async () => {
  const user = await setup("10");
  await user.click(screen.getByRole("button", { name: `${K}.addItem` }));
  const field = priceField(`${K}.newItem`);
  await user.clear(field);
  await user.type(field, "8.25");
  await user.click(importButton());
  await waitFor(() => expect(mockImport).toHaveBeenCalled());
  expect(importedItems()[1].price).toBe(8.25);
});

it("does not import a price that can be read two ways", async () => {
  const user = await setup("10");
  await user.clear(priceField());
  await user.type(priceField(), "12.500");
  await user.click(importButton());
  expect(mockImport).not.toHaveBeenCalled();
  expect(screen.getByText(`${K}.errors.invalidPrice:Soup`)).toBeInTheDocument();
  expect(priceField()).toHaveAttribute("aria-invalid", "true");

  await user.clear(priceField());
  await user.type(priceField(), "12500");
  await user.click(importButton());
  await waitFor(() => expect(mockImport).toHaveBeenCalled());
  expect(importedItems()[0].price).toBe(12500);
});

it("shows a printed price it cannot read instead of importing 0", async () => {
  const user = await setup("10 / 15");
  expect(priceField()).toHaveValue("10 / 15");
  await user.click(importButton());
  expect(mockImport).not.toHaveBeenCalled();
});

it("shows the delete-category button without hovering", async () => {
  await setup("10");
  const button = screen.getByRole("button", { name: `${K}.deleteCategory` });
  expect(button.className).not.toMatch(/(^| )opacity-0( |$)/);
});
