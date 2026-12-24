const hasActiveZone = (zones: unknown): boolean =>
  Array.isArray(zones) &&
  zones.some((zone: { is_active?: boolean } | null) => zone?.is_active === true);

/** Mirrors the backend rule: a name plus an http(s) URL. */
const hasUsablePartnerLink = (links: unknown): boolean =>
  Array.isArray(links) &&
  links.some(
    (link: { name?: string; url?: string } | null) =>
      Boolean(link?.name?.trim()) && /^https?:\/\/\S/i.test(link?.url?.trim() ?? ""),
  );

export const buildDeliveryToggleSettings = <
  TSettings extends Record<string, unknown>,
>(
  currentSettings: TSettings,
  enabled: boolean,
): TSettings & {
  delivery_enabled: boolean;
  third_party_enabled?: boolean;
  in_house_delivery_enabled?: boolean;
} => {
  // Never round-trip payment_mode from the GET DTO — the resolved mode can
  // clobber the operator's stored preference (DEL-OP-2). Match
  // DeliverySettings.buildDeliverySettingsPayload which strips it when the
  // field is not intentionally edited.
  const { payment_mode: _paymentMode, ...rest } = currentSettings as TSettings & {
    payment_mode?: unknown;
  };

  // Disable: defensively clear sub-flags client-side so the public page hides
  // delivery immediately, even before the server's normalization round-trip.
  if (!enabled) {
    return {
      ...(rest as TSettings),
      delivery_enabled: false,
      third_party_enabled: false,
      in_house_delivery_enabled: false,
    };
  }
  // Enable: disabling cleared the sub-flags, so derive them again from what the
  // merchant has configured. Sending the stored values back would leave delivery
  // "on" with nothing for guests to order through. The server rejects a flag with
  // nothing behind it, and allows delivery_enabled=true with neither as a
  // setup-in-progress state.
  return {
    ...(rest as TSettings),
    delivery_enabled: true,
    in_house_delivery_enabled: hasActiveZone(rest.zones),
    third_party_enabled: hasUsablePartnerLink(rest.external_partner_links),
  };
};

export interface ReservationTogglePayload {
  enabled: boolean;
}

export const buildReservationTogglePayload = (
  enabled: boolean,
): ReservationTogglePayload => ({
  enabled,
});
