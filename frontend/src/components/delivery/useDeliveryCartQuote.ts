import { useEffect, useMemo, useState } from "react";
import {
  guestDeliveryApi,
  type DeliveryQuoteDto,
  type DeliveryQuoteRequest,
} from "@/api/delivery";
import { asDollars } from "@/types/money";
import { cartToCheckoutItems, type CartItem } from "./deliveryCart";

/** Lets quick quantity taps settle into one request. */
const CART_QUOTE_DELAY_MS = 500;

const DELIVERABLE = ["quote_available", "below_minimum"];

/**
 * The server's prices for this delivery cart: automatic offers, tax, fees and
 * the delivery fee, exactly as checkout bills them. Null while the quote for
 * the current cart is not there; callers then show catalog prices, and placing
 * the order asks again.
 */
export function useDeliveryCartQuote(
  businessId: number | undefined,
  cart: CartItem[],
  address: DeliveryQuoteRequest["delivery_address"] | undefined,
): DeliveryQuoteDto | null {
  // Keyed by content, so a parent that rebuilds the objects does not refetch.
  const body = useMemo(
    () =>
      address && cart.length > 0
        ? JSON.stringify({
            order_subtotal: asDollars(0),
            delivery_address: address,
            items: cartToCheckoutItems(cart),
          })
        : null,
    [address, cart],
  );
  const [result, setResult] = useState<{
    body: string;
    quote: DeliveryQuoteDto;
  } | null>(null);

  useEffect(() => {
    if (!businessId || !body) return;
    let stale = false;
    const timer = setTimeout(async () => {
      try {
        const quote = await guestDeliveryApi.quote(businessId, JSON.parse(body));
        if (!stale) setResult({ body, quote });
      } catch {
        // Catalog prices stay on screen; placing the order reports the problem.
      }
    }, CART_QUOTE_DELAY_MS);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [businessId, body]);

  if (!result || result.body !== body) return null;
  const { quote } = result;
  return quote?.pricing && DELIVERABLE.includes(quote.reason_code)
    ? quote
    : null;
}
