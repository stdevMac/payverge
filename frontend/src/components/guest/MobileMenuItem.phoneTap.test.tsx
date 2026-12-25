/** @jest-environment jsdom */
/**
 * On Android and iOS a NextUI Button calls its deprecated onClick with a press
 * event that has no stopPropagation(). The guest "Add" button threw there and
 * added nothing, while it worked with a mouse. This test keeps the real Button.
 */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

import { MobileMenuItem } from "./MobileMenuItem";
import type { MenuItem } from "../../api/business";

jest.mock("./ImageCarousel", () => ({ ImageCarousel: () => null }));
jest.mock("../common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => <span>{amount}</span>,
}));

const item = {
  id: "m1",
  name: "Margherita",
  price: 12,
  is_available: true,
} as MenuItem;

const PHONES = {
  Android:
    "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/130 Mobile Safari/537.36",
  iPhone:
    "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 Version/17.5 Mobile/15E148 Safari/604.1",
};

describe("MobileMenuItem on a phone", () => {
  afterEach(() => jest.restoreAllMocks());

  it.each(Object.entries(PHONES))("adds the dish on %s", (name, userAgent) => {
    jest.spyOn(window.navigator, "userAgent", "get").mockReturnValue(userAgent);
    Object.defineProperty(window.navigator, "platform", {
      value: name === "iPhone" ? "iPhone" : "Linux armv8l",
      configurable: true,
    });
    const onAddToCart = jest.fn();
    const onItemClick = jest.fn();
    render(
      <MobileMenuItem
        item={item}
        isAnimating={false}
        isAdded={false}
        quantity={0}
        defaultCurrency="USD"
        displayCurrency="USD"
        locale="en"
        onItemClick={onItemClick}
        onAddToCart={onAddToCart}
        isOrderingEnabled
        t={(key) => key}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: /menu\.add/ }));

    expect(onAddToCart).toHaveBeenCalledTimes(1);
    expect(onItemClick).not.toHaveBeenCalled();
  });

  it("confirms an added dish on the button, without covering the dish", () => {
    const { container } = render(
      <MobileMenuItem
        item={item}
        isAnimating
        isAdded
        quantity={2}
        defaultCurrency="USD"
        displayCurrency="USD"
        locale="en"
        onItemClick={jest.fn()}
        onAddToCart={jest.fn()}
        isOrderingEnabled
        t={(key) => key}
      />,
    );
    expect(screen.queryByText("menu.itemAdded")).toBeNull();
    expect(container.querySelector(".absolute.inset-0")).toBeNull();
    expect(screen.getByRole("button", { name: /menu\.added/ })).toHaveTextContent(
      "menu.added2",
    );
  });
});
