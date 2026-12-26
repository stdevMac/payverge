/** @jest-environment jsdom */
import React from "react";
import { render, screen } from "@testing-library/react";

import { GuestMenuViews } from "./GuestMenuViews";
import type { Business, MenuCategory } from "../../api/business";

jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    currentLanguage: "ar",
    t: (key: string) => key,
  }),
}));

jest.mock("./ImageCarousel", () => ({ ImageCarousel: () => <div /> }));

jest.mock("../common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => <span>{amount}</span>,
}));

const categories = [
  {
    id: "mains",
    name: "Mains",
    description: "Lunch and dinner anchors.",
    items: [
      {
        id: "item-1",
        name: "Harvest Bowl",
        description: "Vegetables and grains.",
        price: 18,
        is_available: true,
      },
    ],
  },
] as unknown as MenuCategory[];

type ViewMode = React.ComponentProps<typeof GuestMenuViews>["viewMode"];

it.each<ViewMode>(["detailed", "compact", "grid", "category-tabs"])(
  "untranslated descriptions pick their own direction in the %s view",
  (viewMode) => {
    render(
      <GuestMenuViews
        categories={categories}
        business={{ name: "Testaurant" } as unknown as Business}
        tableCode="T1"
        currentBill={null}
        viewMode={viewMode}
        activeCategory={0}
        onAddToCart={jest.fn()}
        onItemClick={jest.fn()}
        isOrderingEnabled
      />,
    );
    for (const text of ["Lunch and dinner anchors.", "Vegetables and grains."]) {
      for (const node of screen.queryAllByText(text)) {
        expect(node).toHaveAttribute("dir", "auto");
      }
    }
    // The compact view shows no category description.
    expect(
      screen.getAllByText(/anchors\.|grains\./).length,
    ).toBeGreaterThan(0);
  },
);

it.each<ViewMode>(["detailed", "compact", "category-tabs"])(
  "a long dish name gives way to the price in the %s view",
  (viewMode) => {
    render(
      <GuestMenuViews
        categories={categories}
        business={{ name: "Testaurant" } as unknown as Business}
        tableCode="T1"
        currentBill={null}
        viewMode={viewMode}
        activeCategory={0}
        onAddToCart={jest.fn()}
        onItemClick={jest.fn()}
        isOrderingEnabled
      />,
    );
    // Without min-width 0 a one-line name widens its column and pushes the
    // price out of the card.
    // The detailed view also renders the phone card, first.
    const name = screen
      .getAllByText("Harvest Bowl", { selector: "button" })
      .at(-1);
    let column: Element | null = name!.closest(".flex-1:not(h3)");
    expect(column).not.toBeNull();
    while (column) {
      expect(column).toHaveClass("min-w-0");
      column = column.parentElement?.closest(".flex-1") ?? null;
    }
  },
);
