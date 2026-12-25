import { applyQuotedPrices } from "./_cartPrices";
import type { CartItem } from "./_types";

const dish = (over: Record<string, unknown> = {}) =>
  ({
    itemType: "menu_item",
    name: "Milanesa",
    menuItemId: "m1",
    price: 10,
    quantity: 2,
    ...over,
  }) as unknown as CartItem;
const line = (over: Record<string, unknown> = {}) => ({
  line_type: "menu_item",
  unit_price: 10,
  quantity: 2,
  subtotal: 20,
  ...over,
});

describe("applyQuotedPrices", () => {
  it("keeps the same cart when the prices agree", () => {
    const cart = [dish()];
    expect(applyQuotedPrices(cart, [line()])).toEqual({ cart, changed: [] });
    expect(applyQuotedPrices(cart, [line()]).cart).toBe(cart);
  });

  it("takes the new price and names the dish", () => {
    const result = applyQuotedPrices(
      [dish()],
      [line({ unit_price: 12.5, subtotal: 25 })],
    );
    expect(result.cart[0].price).toBe(12.5);
    expect(result.changed).toEqual([{ name: "Milanesa", price: 12.5 }]);
  });

  it("follows a changed option price", () => {
    const cart = [dish({ addOns: [{ id: "o", name: "Egg", price: 1 }] })];
    const result = applyQuotedPrices(cart, [line({ subtotal: 24 })]);
    expect(result.cart[0]).toMatchObject({
      price: 10,
      addOns: [{ name: "Egg", price: 2 }],
    });
    expect(result.changed).toEqual([{ name: "Milanesa", price: 12 }]);
  });

  it("skips bundle parts and discounts, and refuses lines that do not match", () => {
    const cart = [dish()];
    const extra = [
      line({ line_type: "bundle_item", unit_price: 0, subtotal: 0 }),
      line({ line_type: "discount", unit_price: -3, subtotal: -3 }),
    ];
    expect(
      applyQuotedPrices(cart, [line({ unit_price: 11, subtotal: 22 }), ...extra])
        .changed,
    ).toHaveLength(1);
    expect(applyQuotedPrices(cart, []).cart).toBe(cart);
    expect(applyQuotedPrices(cart, [line({ quantity: 3 })]).cart).toBe(cart);
  });
});
