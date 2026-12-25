/** @jest-environment jsdom */
/**
 * F21: public storefront menu items need a native, named details control so
 * keyboard activation works without turning the entire card into a button.
 */
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import PublicMenuDisplay from "../PublicMenuDisplay";

jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: (key: string, values?: Record<string, unknown>) =>
      key === "accessibility.openItem" ? `Open ${values?.name}` : key,
  }),
}));

// Render CurrencyPrice as its amount to keep the test focused.
jest.mock("@/components/common/CurrencyConverter", () => ({
  __esModule: true,
  CurrencyPrice: ({ amount }: { amount: number }) => <span>{amount}</span>,
}));

const baseProps = {
  customUrl: "test",
  businessId: 1,
  businessName: "Test",
  categories: [
    {
      name: "Mains",
      description: "",
      items: [
        {
          id: "i1",
          name: "Grilled Steak",
          description: "Char-grilled",
          price: 25,
          images: [],
          options: [],
          allergens: [],
          dietary_tags: [],
          is_available: true,
          item_type: "menu_item" as const,
          menu_item_id: "i1",
        },
      ],
    },
  ],
  offers: [],
  bundles: [],
  loading: false,
  designSettings: {
    primary_color: "#1a6b6a",
    secondary_color: "#2a8b8a",
    corner_radius: "medium",
    shadow_intensity: "subtle",
    font_family: "Inter",
  },
  businessCurrencies: { default_currency: "USD", display_currency: "USD" },
};

describe("PublicMenuDisplay item card keyboard access (F21)", () => {
  it("exposes a native details button with a contextual accessible name", () => {
    render(<PublicMenuDisplay {...(baseProps as any)} />);
    const details = screen.getByRole("button", { name: "Open Grilled Steak" });
    expect(details.tagName).toBe("BUTTON");
    expect(details.closest("article")).not.toHaveAttribute("role", "button");
  });

  it("keeps the choices near the top of the dish window", async () => {
    const show = (images: string[]) => {
      const [category] = baseProps.categories;
      const props = {
        ...baseProps,
        categories: [
          { ...category, items: [{ ...category.items[0], images }] },
        ],
      };
      const view = render(<PublicMenuDisplay {...(props as any)} />);
      fireEvent.click(
        screen.getByRole("button", { name: "Open Grilled Steak" }),
      );
      return view;
    };
    // No photo, no empty picture in its place.
    const { unmount } = show([]);
    const dialog = await screen.findByRole("dialog");
    expect(dialog.querySelector(".bg-gray-100.rounded-xl")).toBeNull();
    unmount();
    show(["/steak.jpg"]);
    const photo = (await screen.findByRole("dialog")).querySelector(
      ".bg-gray-100.rounded-xl",
    );
    expect(photo).toHaveClass("h-56", "md:aspect-square");
    expect(photo).not.toHaveClass("aspect-square");
  });

  it("leaves the price and description outside the control's label", () => {
    render(<PublicMenuDisplay {...(baseProps as any)} />);
    const details = screen.getByRole("button", { name: "Open Grilled Steak" });
    expect(details).toHaveTextContent(/^Grilled Steak$/);
    // ...while a tap anywhere on the card still opens the dish.
    fireEvent.click(screen.getByText("Char-grilled"));
    expect(
      screen.getByRole("dialog", { name: "Grilled Steak" }),
    ).toBeInTheDocument();
  });

  it("opens the item modal through keyboard activation", async () => {
    const user = userEvent.setup();
    render(<PublicMenuDisplay {...(baseProps as any)} />);
    const details = screen.getByRole("button", { name: "Open Grilled Steak" });

    details.focus();
    await user.keyboard("{Enter}");

    expect(
      screen.getByRole("dialog", { name: "Grilled Steak" }),
    ).toHaveAttribute("aria-modal", "true");
  });
});
