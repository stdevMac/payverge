/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { deliveryApi } from "@/api/delivery";
import { DeliveryToggle } from "../DeliveryToggle";

jest.mock("@/api/delivery", () => ({
  deliveryApi: {
    getDeliverySettings: jest.fn(),
    updateDeliverySettings: jest.fn(),
  },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

// A stored partner link that is no longer accepted kept delivery on.
it("sends the switches and nothing else when delivery is turned off", async () => {
  const update = deliveryApi.updateDeliverySettings as jest.Mock;
  update.mockResolvedValue({});
  (deliveryApi.getDeliverySettings as jest.Mock).mockResolvedValue({
    delivery_enabled: true,
    in_house_delivery_enabled: true,
    third_party_enabled: true,
    zones: [{ id: 1, name: "A", is_active: true }],
    external_partner_links: [{ name: "Old", url: "https://old.example" }],
  });
  render(<DeliveryToggle businessId={1} enabled variant="button" />);
  fireEvent.click(screen.getByText("deliveryToggle.button.disable"));
  fireEvent.click(
    await screen.findByText("deliveryToggle.disableModal.buttons.confirm"),
  );
  await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
  expect(update).toHaveBeenCalledWith(1, {
    delivery_enabled: false,
    in_house_delivery_enabled: false,
    third_party_enabled: false,
  });
});
