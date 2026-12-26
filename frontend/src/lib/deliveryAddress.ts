import { countryDisplayName } from "@/lib/isoCountries";

interface DeliveryAddressParts {
  street?: string | null;
  apartment?: string | null;
  city?: string | null;
  state?: string | null;
  postal_code?: string | null;
  country?: string | null;
  formatted_address?: string | null;
}

/**
 * A delivery address on one line, for people. The stored `formatted_address`
 * ends in the country code when the form had one, so it only stands in for an
 * address without its parts.
 */
export function deliveryAddressText(
  address: DeliveryAddressParts | null | undefined,
  locale: string = "en",
): string {
  if (!address) return "";
  if (!address.street?.trim() && address.formatted_address) {
    return address.formatted_address;
  }
  return [
    address.street,
    address.apartment,
    address.city,
    address.state,
    address.postal_code,
    countryDisplayName(address.country, locale),
  ]
    .map((part) => part?.trim())
    .filter(Boolean)
    .join(", ");
}
