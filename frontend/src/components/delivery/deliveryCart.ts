import type { DeliveryCheckoutItemInput } from "@/api/delivery";
import { asDollars } from "@/types/money";

export interface CartItem {
  /** Unique key for the cart line (item id + selected options hash) */
  key: string;
  menu_item_name: string;
  menu_item_id?: string;
  quantity: number;
  unit_price: number;
  item_type?: string;
  bundle_id?: number;
  options: Array<{ name: string; price_change: number }>;
  special_requests?: string;
}

export function cartToCheckoutItems(
  cart: CartItem[],
): DeliveryCheckoutItemInput[] {
  return cart.map((item) => ({
    menu_item_name: item.menu_item_name,
    menu_item_id: item.menu_item_id,
    quantity: item.quantity,
    price: asDollars(
      item.unit_price + item.options.reduce((s, o) => s + o.price_change, 0),
    ),
    options: item.options.map((o) => ({
      name: o.name,
      price_change: asDollars(o.price_change),
    })),
    special_requests: item.special_requests,
    item_type: item.item_type,
    bundle_id: item.bundle_id,
  }));
}
