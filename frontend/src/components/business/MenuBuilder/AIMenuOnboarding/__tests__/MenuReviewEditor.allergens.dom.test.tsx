/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import MenuReviewEditor from "../MenuReviewEditor";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es", setLocale: jest.fn() }),
  getTranslation: jest.requireActual("@/i18n/getTranslation").getTranslation,
}));
jest.mock("@/api/business", () => ({
  importExtractedMenu: jest.fn(),
  regenerateMenuItemImage: jest.fn(),
}));

it("shows both allergens of a wide word, each with a remove button named in Spanish", async () => {
  render(
    <MenuReviewEditor
      businessId={7}
      extractedMenu={{
        restaurant_name: "R",
        currency: "$",
        categories: [
          {
            name: "Platos",
            items: [
              {
                name: "Paella",
                price: "10",
                description: "",
                category: "Platos",
                allergens: ["Shellfish", "mollusc", "nuts"],
                add_ons: [],
                dietary_tags: ["vegan"],
              },
            ],
          },
        ],
      }}
      currency="USD"
      onImport={jest.fn()}
      onCancel={jest.fn()}
    />,
  );
  const removes = () =>
    screen
      .getAllByRole("button", { name: /^Quitar/ })
      .map((button) => button.getAttribute("aria-label"));
  expect(removes()).toHaveLength(5);
  expect(removes()).toContain("Quitar Crustáceos de Paella");
  expect(screen.queryByRole("button", { name: "close chip" })).toBeNull();

  await userEvent.click(
    screen.getByRole("button", { name: "Quitar Crustáceos de Paella" }),
  );
  // The chip leaves with a short animation.
  await waitFor(() => expect(removes()).toHaveLength(4));
  expect(removes()).not.toContain("Quitar Crustáceos de Paella");
});
