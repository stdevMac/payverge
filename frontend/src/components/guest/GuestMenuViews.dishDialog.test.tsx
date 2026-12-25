/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

import { GuestMenuViews } from "./GuestMenuViews";
import type { Business, MenuCategory } from "../../api/business";

jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    currentLanguage: "en",
    t: (key: string, params?: Record<string, string | number>) => {
      const table: Record<string, string> = {
        "menu.add": "Add",
        "menu.addToCart": "Add to Cart",
        "menu.itemAdded": "Added {quantity}!",
        "menu.itemAddedNamed": "Added {quantity} {name}!",
        "menu.quantityQ": "Quantity:",
        "menu.close": "Close",
        "menu.required": "Required",
        "menu.chooseRequired": "Choose {options} first",
        "menu.kitchenNote": "Note for the kitchen",
        "menu.unavailable": "Unavailable",
        "menu.totalLabel": "Total",
        "accessibility.openItem": "Open {name}",
        "accessibility.addItemToOrder": "Add {name} to order",
        "accessibility.increaseItemQuantity": "Increase {name} quantity",
        "accessibility.decreaseItemQuantity": "Decrease {name} quantity",
      };
      const raw = table[key] ?? key;
      if (!params) return raw;
      return Object.entries(params).reduce(
        (acc, [name, value]) => acc.replaceAll(`{${name}}`, String(value)),
        raw,
      );
    },
  }),
}));

jest.mock("./ImageCarousel", () => ({
  ImageCarousel: () => <div data-testid="carousel" />,
}));

jest.mock("../common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => <span>{amount}</span>,
}));

jest.mock("next/image", () => ({
  __esModule: true,
  // eslint-disable-next-line @next/next/no-img-element
  default: ({ alt = "", ...props }: any) => <img alt={alt} {...props} />,
}));

const dish = (over: Record<string, unknown> = {}) => ({
  id: "item-1",
  name: "Milanesa",
  description: "With fries",
  price: 21,
  is_available: true,
  options: [
    { id: "side", name: "Side", price_change: 0, is_required: true },
    { id: "egg", name: "Egg", price_change: 2, is_required: false },
  ],
  ...over,
});

function renderDish(
  over: Record<string, unknown> = {},
  props: Record<string, unknown> = {},
) {
  const onAddToCart = jest.fn();
  render(
    <GuestMenuViews
      categories={
        [{ id: "m", name: "Mains", items: [dish(over)] }] as unknown as MenuCategory[]
      }
      business={{ name: "Testaurant" } as unknown as Business}
      tableCode="T1"
      currentBill={null}
      viewMode="detailed"
      activeCategory={0}
      onAddToCart={onAddToCart}
      onItemClick={jest.fn()}
      isOrderingEnabled
      {...props}
    />,
  );
  return onAddToCart;
}

const addButtons = () => screen.getAllByRole("button", { name: /^Add.*Milanesa/ });
const lastAdd = () => addButtons()[addButtons().length - 1];

describe("GuestMenuViews dish dialog", () => {
  it("opens the dish from quick add when a required option is missing, and says which", () => {
    const onAddToCart = renderDish();
    fireEvent.click(addButtons()[0]);
    expect(onAddToCart).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText("Required")).toBeInTheDocument();

    fireEvent.click(lastAdd());
    expect(onAddToCart).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("Choose Side first");

    fireEvent.click(screen.getByRole("button", { name: /^Side/ }));
    expect(screen.queryByText("Choose Side first")).toBeNull();
    fireEvent.click(lastAdd());
    expect(onAddToCart).toHaveBeenCalledTimes(1);
  });

  it("sends the kitchen note with the dish", () => {
    const onAddToCart = renderDish({ options: [] });
    fireEvent.click(screen.getAllByRole("button", { name: "Open Milanesa" })[0]);
    fireEvent.change(screen.getByLabelText("Note for the kitchen"), {
      target: { value: " no onion " },
    });
    fireEvent.click(lastAdd());
    expect(onAddToCart.mock.calls[0][3]).toBe("no onion");
  });

  it("opens a dish asked for elsewhere with its quantity and note", () => {
    const onDishClosed = jest.fn();
    const onAddToCart = renderDish(
      {},
      {
        dishToOpen: { item: dish(), quantity: 2, note: "no onion" },
        onDishClosed,
      },
    );
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByLabelText("Note for the kitchen")).toHaveValue("no onion");
    fireEvent.click(screen.getByRole("button", { name: /^Side/ }));
    expect(onDishClosed).not.toHaveBeenCalled();
    fireEvent.click(lastAdd());
    expect(onAddToCart).toHaveBeenCalledTimes(1);
    expect(onAddToCart.mock.calls[0].slice(2, 4)).toEqual([2, "no onion"]);
    expect(onDishClosed).toHaveBeenCalledTimes(1);
  });

  it("shows no price for an option that costs nothing", () => {
    renderDish();
    fireEvent.click(screen.getAllByRole("button", { name: "Open Milanesa" })[0]);
    expect(screen.getByRole("button", { name: /^Side/ })).not.toHaveTextContent(
      /\d/,
    );
    expect(screen.getByRole("button", { name: /^Egg/ })).toHaveTextContent("2");
  });

  it("closes on Back instead of leaving the menu", async () => {
    renderDish();
    fireEvent.click(screen.getAllByRole("button", { name: "Open Milanesa" })[0]);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await act(async () => {
      window.history.back();
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});

describe("GuestMenuViews unavailable dishes", () => {
  it("shows the badge in place of Add", () => {
    renderDish({ is_available: false });
    // The phone and the desktop card, of which CSS shows one.
    expect(screen.getAllByText("Unavailable")).toHaveLength(2);
    expect(screen.queryByRole("button", { name: /^Add.*Milanesa/ })).toBeNull();
  });

  it("marks no dish when the whole venue takes no orders", () => {
    renderDish({}, { isOrderingEnabled: false });
    expect(screen.queryByText("Unavailable")).toBeNull();
  });
});
