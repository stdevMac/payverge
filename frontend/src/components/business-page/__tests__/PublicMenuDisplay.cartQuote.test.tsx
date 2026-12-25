/** @jest-environment jsdom */
// Automatic offers are priced by the server: the cart must show the same
// discount, fee and total that checkout bills.
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import PublicMenuDisplay from "../PublicMenuDisplay";
import { guestDeliveryApi } from "@/api/delivery";

const t = (k: string) => k;
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({ t }),
}));
jest.mock("@/api/delivery", () => ({
  ...jest.requireActual("@/api/delivery"),
  guestDeliveryApi: { quote: jest.fn(), getSettings: jest.fn() },
}));

const quoteMock = guestDeliveryApi.quote as jest.Mock;

const menuProps = () => {
  const props = {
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
            menu_item_id: "i1",
            name: "Steak",
            description: "",
            price: 25,
            images: [],
            options: [],
            allergens: [],
            dietary_tags: [],
            is_available: true,
            item_type: "menu_item",
          },
        ],
      },
    ],
    loading: false,
    isOpen: true,
    deliveryAvailable: true,
    designSettings: { primary_color: "#1a6b6a", secondary_color: "#2a8b8a" },
    businessCurrencies: { default_currency: "USD", display_currency: "USD" },
    fulfillmentContext: {
      delivery_address: { street: "1 Main St", city: "X", country: "US" },
      quote: {
        reason_code: "quote_available",
        delivery_fee: 5,
        free_delivery_minimum: 50,
        minimum_order_amount: 24,
        estimated_total_minutes: 30,
      },
    },
  };
  return props;
};
const renderMenu = () => {
  render(<PublicMenuDisplay {...(menuProps() as any)} />);
  fireEvent.click(screen.getByText("Steak"));
  fireEvent.click(screen.getByTestId("add-to-cart-btn"));
  fireEvent.click(screen.getByTestId("open-cart-btn"));
};

beforeEach(() => {
  jest.useFakeTimers();
  quoteMock.mockReset();
  window.sessionStorage.clear();
});
afterEach(() => jest.useRealTimers());

const settle = () => act(async () => void (await jest.advanceTimersByTimeAsync(600)));

it("shows the discount and the total checkout will bill", async () => {
  quoteMock.mockResolvedValue({
    reason_code: "quote_available",
    delivery_fee: 5,
    pricing: { subtotal: 25, discount: 5, net_subtotal: 20, tax: 2, service_fee: 1 },
  });
  renderMenu();
  expect(screen.getByTestId("checkout-btn")).toHaveTextContent("$30.00");
  await settle();

  expect(quoteMock).toHaveBeenCalledTimes(1);
  expect(quoteMock.mock.calls[0][1].items).toEqual([
    expect.objectContaining({ menu_item_id: "i1", quantity: 1, price: 25 }),
  ]);
  expect(screen.getByTestId("cart-discount")).toHaveTextContent("-$5.00");
  expect(screen.getByTestId("checkout-btn")).toHaveTextContent("$28.00");
  // $20 is charged but the $24 minimum counts the price before the offer.
  expect(screen.getByTestId("checkout-btn")).toBeEnabled();
});

it("sends one quote for quick quantity taps and none again for the same cart", async () => {
  quoteMock.mockResolvedValue({ reason_code: "quote_available", delivery_fee: 5 });
  renderMenu();
  fireEvent.click(screen.getByLabelText("publicMenu.increaseQuantity"));
  fireEvent.click(screen.getByLabelText("publicMenu.increaseQuantity"));
  await settle();
  await settle();
  expect(quoteMock).toHaveBeenCalledTimes(1);
  expect(quoteMock.mock.calls[0][1].items[0].quantity).toBe(3);
});

it("keeps catalog prices when the quote fails", async () => {
  quoteMock.mockRejectedValue(new Error("offline"));
  renderMenu();
  await settle();
  expect(screen.queryByTestId("cart-discount")).not.toBeInTheDocument();
  expect(screen.getByTestId("checkout-btn")).toHaveTextContent("$30.00");
});

describe("a bundle with a dish that needs a choice", () => {
  const withBundle = (itemOrderability = {}) => {
    const props: any = menuProps();
    props.categories[0].items[0].options = [
      { id: "point", name: "Medium", price_change: 0, is_required: true },
      { id: "sauce", name: "Sauce", price_change: 2, is_required: false },
    ];
    props.bundles = [
      {
        id: 7,
        name: "Dinner",
        price: 20,
        is_active: true,
        items: [{ menu_item_id: "i1", quantity: 1 }],
      },
    ];
    return { ...props, itemOrderability };
  };

  it("asks before adding, and sends the choice and its price", async () => {
    quoteMock.mockResolvedValue({ reason_code: "quote_available", delivery_fee: 5 });
    const { rerender } = render(<PublicMenuDisplay {...withBundle()} />);
    fireEvent.click(screen.getAllByText("Dinner")[1]);
    fireEvent.click(screen.getByTestId("add-to-cart-btn"));
    expect(screen.getByRole("alert")).toHaveTextContent("menu.chooseRequired");
    expect(screen.queryByTestId("open-cart-btn")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Medium/ }));
    fireEvent.click(screen.getByRole("button", { name: /Sauce/ }));
    fireEvent.click(screen.getByTestId("add-to-cart-btn"));
    fireEvent.click(screen.getByTestId("open-cart-btn"));
    expect(screen.getByTestId("cart-panel")).toHaveTextContent(
      "Steak: Medium, Sauce",
    );
    await settle();
    expect(quoteMock.mock.calls[0][1].items).toEqual([
      expect.objectContaining({
        bundle_id: 7,
        price: 22,
        bundle_choices: [
          {
            menu_item_id: "i1",
            options: [
              expect.objectContaining({ id: "point" }),
              expect.objectContaining({ id: "sauce", price_change: 2 }),
            ],
          },
        ],
      }),
    ]);

    // Closing for the day is not a reason to empty the cart; a sold out dish is.
    rerender(
      <PublicMenuDisplay
        {...withBundle({ i1: { state: "business_closed", orderable: false } })}
      />,
    );
    expect(screen.getByTestId("cart-panel")).toHaveTextContent("Dinner");
    rerender(
      <PublicMenuDisplay
        {...withBundle({ i1: { state: "inventory_out", orderable: false } })}
      />,
    );
    expect(screen.queryByTestId("cart-panel")).not.toBeInTheDocument();
  });
});
