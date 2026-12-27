/** @jest-environment jsdom */
import React from "react";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ExtractedMenu } from "@/api/business";
import MenuReviewEditor from "../MenuReviewEditor";

let mockLocale = "en";
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: mockLocale, setLocale: jest.fn() }),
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
  mockLocale = "en";
  mockImport.mockResolvedValue({ requires_confirmation: false });
});

it("says under a price it cannot read what to do", async () => {
  await setup("10 / 12");
  expect(screen.getByText(`${K}.checkPrice`)).toBeInTheDocument();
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
    expect(screen.getByText(new RegExp(`${K}.addsToMenu`))).toBeInTheDocument();
    expect(screen.getByText(new RegExp(`${K}.joinsExisting`))).toBeInTheDocument();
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

  describe("with some of these dishes", () => {
    const renderRepeated = () => {
      const [mains] = menuWith("10").categories;
      render(
        <MenuReviewEditor
          businessId={7}
          extractedMenu={{
            ...menuWith("10"),
            categories: [
              { ...mains, items: [...mains.items, { ...mains.items[0], name: "Stew" }] },
            ],
          }}
          currency="ARS"
          currentCategories={[{ name: "Lunch", items: [{ name: " soup" }] }]}
          onImport={jest.fn()}
          onCancel={jest.fn()}
        />,
      );
      return userEvent.setup();
    };
    const importedDishes = () =>
      importedItems().map((item: { name: string }) => item.name);

    it("warns, and asks before it adds them again", async () => {
      const user = renderRepeated();
      expect(screen.getByText(new RegExp(`${K}.repeatedDishesOne Soup$`))).toBeInTheDocument();
      await user.click(importButton());
      const dialog = await screen.findByRole("dialog");
      expect(mockImport).not.toHaveBeenCalled();
      await user.click(within(dialog).getByRole("button", { name: `${K}.addRepeated` }));
      await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(1));
      expect(importedDishes()).toEqual(["Soup", "Stew"]);
    });

    it("leaves them out when asked", async () => {
      const user = renderRepeated();
      await user.click(screen.getByRole("button", { name: `${K}.leaveOutRepeated` }));
      await user.click(importButton());
      await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(1));
      expect(importedDishes()).toEqual(["Stew"]);
    });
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

describe("the starting price", () => {
  it.each([
    ["en", "USD", "17.5", "17.50"],
    ["es-AR", "ARS", "24.900,50", "24900,50"],
    ["en", "USD", ".75", "0.75"],
    ["es", "CLP", "9.800", "9800"],
  ])("in %s and %s shows %p as %p", async (locale, currency, printed, shown) => {
    mockLocale = locale;
    const user = await setup(printed, currency);
    expect(priceField()).toHaveValue(shown);
    // Leaving the field untouched changes nothing.
    await user.click(priceField());
    await user.tab();
    expect(priceField()).toHaveValue(shown);
  });

  it("keeps a discount when its field is only visited", async () => {
    render(
      <MenuReviewEditor
        businessId={7}
        extractedMenu={menuWith("10", [{ name: "Half", price: "-3.00" }])}
        currency="USD"
        onImport={jest.fn()}
        onCancel={jest.fn()}
      />,
    );
    const user = userEvent.setup();
    await user.click(priceField("Half"));
    await user.tab();
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(importedItems()[0].options[0].price_change).toBe(-3);
  });
});

describe("a dish that was taken for a category", () => {
  const setupTwo = (currentCategories?: { name: string }[]) => {
    const [mains] = menuWith("10").categories;
    const pie = { ...mains.items[0], name: "Pie" };
    render(
      <MenuReviewEditor
        businessId={7}
        extractedMenu={{
          ...menuWith("10"),
          categories: [mains, { name: "Philly cheesesteak", items: [pie] }],
        }}
        currency="USD"
        onImport={jest.fn()}
        onCancel={jest.fn()}
        currentCategories={currentCategories}
      />,
    );
    return userEvent.setup();
  };
  const imported = () =>
    mockImport.mock.calls[0][1].map(
      ({ name, items }: { name: string; items: { name: string }[] }) => [
        name,
        items.map((item) => item.name),
      ],
    );

  it("goes back to the category above, with the dishes under it", async () => {
    const user = setupTwo();
    await user.click(
      screen.getByRole("button", { name: `${K}.turnIntoDishAria:Philly cheesesteak` }),
    );
    // It has no price yet, so that is the next thing to type.
    await waitFor(() => expect(priceField("Philly cheesesteak")).toHaveFocus());
    await user.type(priceField("Philly cheesesteak"), "13");
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(imported()).toEqual([["Mains", ["Soup", "Philly cheesesteak", "Pie"]]]);
  });

  it("is not lost in a category above that is skipped", async () => {
    const user = setupTwo([{ name: "Mains" }]);
    await user.click(screen.getByRole("checkbox"));
    await user.click(
      screen.getByRole("button", { name: `${K}.turnIntoDishAria:Philly cheesesteak` }),
    );
    await waitFor(() => expect(priceField("Philly cheesesteak")).toHaveFocus());
    await user.type(priceField("Philly cheesesteak"), "13");
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(imported()).toEqual([
      ["aiMenuOnboarding.pasteList.fallbackCategory", ["Philly cheesesteak", "Pie"]],
    ]);
  });

  it("gets a category of its own when it came first", async () => {
    const user = setupTwo();
    await user.click(screen.getByRole("button", { name: `${K}.turnIntoDishAria:Mains` }));
    await user.type(priceField("Mains"), "13");
    await user.click(importButton());
    await waitFor(() => expect(mockImport).toHaveBeenCalled());
    expect(imported()[0]).toEqual([
      "aiMenuOnboarding.pasteList.fallbackCategory",
      ["Mains", "Soup"],
    ]);
  });
});

it("opens an empty description on request", async () => {
  const user = await setup("10");
  const field = () => screen.queryByRole("textbox", { name: `${K}.itemDescriptionAria:Soup` });
  expect(field()).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: `${K}.addDescriptionAria:Soup` }));
  await waitFor(() => expect(field()).toHaveFocus());
  await user.type(field()!, "Hot");
  await user.clear(field()!);
  expect(field()).toBeInTheDocument();
});
