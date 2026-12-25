import type { CartItem } from "./_types";

interface QuotedLine {
  line_type: string;
  unit_price: number;
  quantity: number;
  subtotal: number;
}

const cents = (amount: number) => Math.round(amount * 100);

/**
 * The cart with the prices the server just quoted, and the lines that changed.
 * The server answers one dish or offer line per cart line, in the same order;
 * the dishes inside an offer and the discounts are extra lines. If the two do
 * not line up, nothing is changed.
 */
export function applyQuotedPrices(
  cart: CartItem[],
  quotedLines: readonly QuotedLine[],
): { cart: CartItem[]; changed: Array<{ name: string; price: number }> } {
  const unchanged = { cart, changed: [] };
  const quoted = quotedLines.filter(
    (line) => line.line_type === "menu_item" || line.line_type === "bundle",
  );
  if (
    quoted.length !== cart.length ||
    cart.some(
      (item, index) =>
        item.itemType !== quoted[index].line_type ||
        item.quantity !== quoted[index].quantity,
    )
  ) {
    return unchanged;
  }

  const changed: Array<{ name: string; price: number }> = [];
  const next = cart.map((item, index): CartItem => {
    const line = quoted[index];
    const addOns = item.itemType === "menu_item" ? (item.addOns ?? []) : [];
    const addOnCents = addOns.reduce((sum, a) => sum + cents(a.price), 0);
    const totalCents = Math.round(cents(line.subtotal) / line.quantity);
    // The answer has one sum for all options of a line, not a price for each.
    const addOnChange = totalCents - cents(line.unit_price) - addOnCents;
    const optionsChanged = addOns.length > 0 && addOnChange !== 0;
    if (cents(item.price) === cents(line.unit_price) && !optionsChanged) {
      return item;
    }
    changed.push({ name: item.name, price: totalCents / 100 });
    const priced = { ...item, price: line.unit_price };
    if (priced.itemType !== "menu_item" || !optionsChanged) return priced;
    return {
      ...priced,
      addOns: addOns.map((addOn, position) =>
        position === 0
          ? { ...addOn, price: (cents(addOn.price) + addOnChange) / 100 }
          : addOn,
      ),
    };
  });
  return changed.length > 0 ? { cart: next, changed } : unchanged;
}
