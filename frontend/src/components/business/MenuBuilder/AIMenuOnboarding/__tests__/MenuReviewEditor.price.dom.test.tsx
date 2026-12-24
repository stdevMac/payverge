/** @jest-environment jsdom */
import React from "react";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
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

const menuWith = (
  price: string,
  add_ons: { name: string; price: string }[] = [],
  dietary_tags: string[] = [],
): ExtractedMenu => ({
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
          add_ons,
          dietary_tags,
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
  return userEvent.setup();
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

describe("prices that are missing", () => {
  it("flags an empty price and moves there instead of importing", async () => {
    const user = await setup("");
    expect(priceField()).toHaveValue("");
    expect(screen.getByText(`${K}.needsPrice`)).toBeInTheDocument();
    expect(screen.getByText(`${K}.missingPricesOne`)).toBeInTheDocument();
    await user.click(importButton());
    expect(mockImport).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(`${K}.errors.priceMissing:Soup`);
    await waitFor(() => expect(priceField()).toHaveFocus());

    await user.type(priceField(), "8");
    expect(screen.queryByText(`${K}.needsPrice`)).not.toBeInTheDocument();
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(importedItems()[0].price).toBe(8);
  });

  it("opens the category again when the price in it is needed", async () => {
    const user = await setup("");
    await user.click(screen.getByRole("button", { name: /categories.collapse: Mains/ }));
    expect(screen.queryByRole("textbox", { name: /itemPriceAria/ })).not.toBeInTheDocument();
    await user.click(importButton());
    await waitFor(() => expect(priceField()).toHaveFocus());
  });
});

describe("add-ons", () => {
  const renderWith = (addOnPrice: string) => {
    render(
      <MenuReviewEditor
        businessId={7}
        extractedMenu={menuWith("10", [{ name: "Cheese", price: addOnPrice }], ["vegan"])}
        currency="ARS"
        onImport={jest.fn()}
        onCancel={jest.fn()}
      />,
    );
    return userEvent.setup();
  };

  it("takes a free add-on, and saves an edited price", async () => {
    const user = renderWith("0");
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(1));
    expect(importedItems()[0].options[0].price_change).toBe(0);

    await user.clear(priceField("Cheese"));
    await user.type(priceField("Cheese"), "2.50");
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(2));
    expect(mockImport.mock.calls[1][1][0].items[0].options[0].price_change).toBe(2.5);
  });

  it("asks about an add-on price it cannot read", async () => {
    const user = renderWith("2 / 3");
    expect(priceField("Cheese")).toHaveValue("2 / 3");
    await user.click(importButton());
    expect(mockImport).not.toHaveBeenCalled();
    expect(screen.getByText(`${K}.errors.invalidPrice:Cheese`)).toBeInTheDocument();
    await waitFor(() => expect(priceField("Cheese")).toHaveFocus());
  });

  it("shows the dietary tags that will be imported", () => {
    renderWith("0");
    expect(
      screen.getByText("businessDashboard.dashboard.menuBuilder.items.dietaryTagNames.vegan"),
    ).toBeInTheDocument();
  });
});

describe("a menu that has dishes already", () => {
  const renderOnto = (names: string[]) => {
    render(
      <MenuReviewEditor
        businessId={7}
        extractedMenu={{
          ...menuWith("10"),
          categories: [
            ...menuWith("10").categories,
            { ...menuWith("4").categories[0], name: "Drinks" },
          ],
        }}
        currency="ARS"
        currentCategories={names.map((name) => ({ name }))}
        onImport={jest.fn()}
        onCancel={jest.fn()}
      />,
    );
    return userEvent.setup();
  };
  const importedNames = () =>
    mockImport.mock.calls[0][1].map((category: { name: string }) => category.name);

  it("says that this adds to it, and imports everything unless told otherwise", async () => {
    const user = renderOnto(["mains "]);
    expect(screen.getByText(`${K}.addsToMenu`)).toBeInTheDocument();
    expect(screen.getByRole("checkbox")).not.toBeChecked();
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(importedNames()).toEqual(["Mains", "Drinks"]);
  });

  it("skips the categories that are there when asked", async () => {
    const user = renderOnto(["mains "]);
    await user.click(screen.getByRole("checkbox"));
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(importedNames()).toEqual(["Drinks"]);
  });

  it("does not offer to skip when no name repeats", () => {
    renderOnto(["Breakfast"]);
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  });

  it("does not import nothing", async () => {
    const user = renderOnto(["Mains", "Drinks"]);
    await user.click(screen.getByRole("checkbox"));
    await user.click(importButton());
    expect(mockImport).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(`${K}.errors.nothingToImport`);
  });
});

describe("an import that fails", () => {
  const fail = async (error: unknown) => {
    mockImport.mockReset().mockRejectedValueOnce(error);
    await setup("8.50", "USD");
    await userEvent.click(importButton());
  };

  it("never shows the English transport text", async () => {
    await fail(
      Object.assign(new Error("Something went wrong on our end."), {
        response: { status: 500, data: {} },
      }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(`${K}.errors.importMenu`);
  });

  it("says when the first may have worked, and repeats it with the same key", async () => {
    await fail(Object.assign(new Error("timeout of 30000ms exceeded"), { code: "ECONNABORTED" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(`${K}.errors.importUnknown`);

    mockImport.mockResolvedValueOnce({ requires_confirmation: false });
    await userEvent.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(2));
    const [first, second] = mockImport.mock.calls.map((call) => call[4]);
    expect(first).toEqual(expect.stringMatching(/^[0-9a-f-]{36}$/));
    expect(second).toBe(first);
  });

  it("says that the menu is in already when it was edited after a lost answer", async () => {
    await fail(
      Object.assign(new Error("409"), {
        response: { status: 409, data: { code: "menu_already_imported", error: "x" } },
      }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(`${K}.errors.importedAlready`);
  });

  it("uses another key for another review", async () => {
    await setup("8");
    await userEvent.click(importButton());
    cleanup();
    await setup("8");
    await userEvent.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(2));
    expect(mockImport.mock.calls[0][4]).not.toBe(mockImport.mock.calls[1][4]);
  });

  it("says nothing was imported when the device was offline", async () => {
    await fail(Object.assign(new Error("offline"), { code: "ERR_NETWORK", offline: true }));
    expect(await screen.findByRole("alert")).toHaveTextContent(`${K}.errors.importMenu`);
  });
});
