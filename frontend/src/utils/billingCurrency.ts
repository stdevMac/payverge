/**
 * The currency a venue's stored amounts are in, for labelling money that is
 * shown without conversion. Bills and prices are stored in default_currency;
 * display_currency is only what guests see after conversion, so it is just the
 * fallback for a venue that set nothing else. Undefined while nothing is known.
 */
export const billingCurrency = (
  business:
    | { default_currency?: string; display_currency?: string }
    | null
    | undefined,
): string | undefined =>
  business?.default_currency || business?.display_currency || undefined;
