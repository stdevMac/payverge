import {
  buildDeliveryToggleSettings,
  buildReservationTogglePayload,
} from "@/utils/partnerFallbackToggles";

describe("partner fallback toggle helpers", () => {
  it("turns the configured routes back on when enabling", () => {
    const updated = buildDeliveryToggleSettings(
      {
        external_partner_links: [
          {
            name: "Talabat",
            url: "https://www.talabat.com/store/example",
            provider_key: "talabat",
          },
        ],
        third_party_enabled: false,
        in_house_delivery_enabled: false,
      },
      true,
    );

    expect(updated.delivery_enabled).toBe(true);
    expect(updated.third_party_enabled).toBe(true);
    expect(updated.in_house_delivery_enabled).toBe(false);
    expect(updated.external_partner_links).toEqual([
      {
        name: "Talabat",
        url: "https://www.talabat.com/store/example",
        provider_key: "talabat",
      },
    ]);
  });

  it("restores both routes after switching delivery off and on again", () => {
    const configured = {
      zones: [{ is_active: false }, { is_active: true }],
      external_partner_links: [
        { name: "Talabat", url: "https://www.talabat.com/store/example" },
      ],
      third_party_enabled: true,
      in_house_delivery_enabled: true,
    };

    const off = buildDeliveryToggleSettings(configured, false);
    expect(off.in_house_delivery_enabled).toBe(false);

    const on = buildDeliveryToggleSettings(off, true);
    expect(on.delivery_enabled).toBe(true);
    expect(on.in_house_delivery_enabled).toBe(true);
    expect(on.third_party_enabled).toBe(true);
  });

  it("does not switch on a route the server would reject", () => {
    const updated = buildDeliveryToggleSettings(
      {
        zones: [{ is_active: false }],
        external_partner_links: [
          { name: "", url: "https://example.com" },
          { name: "Partner", url: "ftp://example.com" },
        ],
        third_party_enabled: true,
        in_house_delivery_enabled: true,
      },
      true,
    );

    expect(updated.delivery_enabled).toBe(true);
    expect(updated.in_house_delivery_enabled).toBe(false);
    expect(updated.third_party_enabled).toBe(false);
  });

  it("hides partner visibility when disabling delivery", () => {
    const updated = buildDeliveryToggleSettings(
      {
        external_partner_links: [
          {
            name: "Talabat",
            url: "https://www.talabat.com/store/example",
            provider_key: "talabat",
          },
        ],
        third_party_enabled: true,
      },
      false,
    );

    expect(updated.delivery_enabled).toBe(false);
    expect(updated.third_party_enabled).toBe(false);
    expect(updated.in_house_delivery_enabled).toBe(false);
    expect(updated.external_partner_links).toHaveLength(1);
  });

  it("does not clear reservation partner fallback links when enabling direct reservations", () => {
    const payload = buildReservationTogglePayload(true);

    expect(payload).toEqual({ enabled: true });
    expect(payload).not.toHaveProperty("external_partner_links");
  });

  it("strips resolved payment_mode so the toggle cannot clobber stored preference", () => {
    const updated = buildDeliveryToggleSettings(
      {
        payment_mode: "cash_on_delivery",
        online_payment_available: false,
        third_party_enabled: true,
      },
      true,
    );

    expect(updated.delivery_enabled).toBe(true);
    expect(updated).not.toHaveProperty("payment_mode");
  });
});
