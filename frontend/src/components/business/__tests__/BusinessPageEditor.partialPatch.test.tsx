/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () =>
  require("@/test/nextNavigationMock").createStatefulNavigationMock(),
);
jest.mock("@/components/business/SimpleImageUpload", () => ({
  __esModule: true,
  default: ({ type, onImageUploaded }: { type?: string; onImageUploaded: (url: string) => void }) => (
    <button onClick={() => onImageUploaded("")}>{`remove ${type}`}</button>
  ),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return { useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }), getTranslation: actual.getTranslation };
});
const mockToast = { showSuccess: jest.fn(), showError: jest.fn() };
jest.mock("@/contexts/ToastContext", () => ({ useToast: () => mockToast }));
jest.mock("@/hooks/useBusinessAccess", () => ({ useBusinessAccess: () => ({ hasAccess: true, loading: false }) }));
jest.mock("@/components/business/DesignCustomization", () => ({ __esModule: true, default: () => <div data-testid="design-panel" /> }));
jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    business: { getBusinessPlugins: jest.fn().mockResolvedValue({ plugins: [] }) },
  },
}));
jest.mock("@/api/publicBusiness", () => ({
  getBusinessByCustomUrl: jest.fn().mockResolvedValue(null),
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn().mockResolvedValue({
      name: "Demo", custom_url: "demo", business_page_enabled: true,
      phone: "+15550001111", tax_rate: 7, google_reviews_enabled: true,
      design_settings: { primary_color: "#111111" },
    }),
    getBusinessGalleryImages: jest.fn().mockResolvedValue([]),
    getBusinessOperatingHours: jest.fn().mockResolvedValue([]),
    getBusinessSpecialFeatures: jest.fn().mockResolvedValue([]),
    updateBusiness: jest.fn().mockResolvedValue({}),
    updateBusinessOperatingHours: jest.fn().mockResolvedValue({}),
    updateBusinessSpecialFeatures: jest.fn().mockResolvedValue({}),
    updateBusinessGalleryImages: jest.fn().mockResolvedValue({}),
    updateBusinessDesignSettings: jest.fn().mockResolvedValue({}),
  },
  checkCustomURLAvailability: jest.fn().mockResolvedValue({ available: true }),
}));

import BusinessPageEditor from "@/components/business/BusinessPageEditor";
import { businessApi } from "@/api/business";
import { resetTestUrl } from "@/test/nextNavigationMock";

it("sends only fields this surface owns — no name/phone/tax/google_reviews_enabled round-trip", async () => {
  render(<BusinessPageEditor businessId={1} />);

  const welcome = await screen.findByRole("textbox", { name: /welcome message/i });
  fireEvent.change(welcome, { target: { value: "Hi there" } });
  fireEvent.click(screen.getByRole("button", { name: /save changes/i }));

  await waitFor(() => expect(businessApi.updateBusiness).toHaveBeenCalled());
  const payload = (businessApi.updateBusiness as jest.Mock).mock.calls.at(-1)[1];

  expect(payload.welcome_message).toContain("Hi there");
  expect(payload).not.toHaveProperty("name");
  // Phone belongs to this editor, but it was not edited: another device may
  // have changed it since the page was opened.
  expect(payload).not.toHaveProperty("phone");
  expect(payload).not.toHaveProperty("tax_rate");
  expect(payload).not.toHaveProperty("google_reviews_enabled");
  // An unedited logo may be older than the stored one, so it is not re-sent.
  expect(payload).not.toHaveProperty("logo");
});

it("clears the logo with the explicit flag, once", async () => {
  resetTestUrl("/business/1/dashboard?tab=business-page&section=design");
  (businessApi.getBusiness as jest.Mock).mockResolvedValueOnce({
    name: "Demo", custom_url: "demo", logo: "/media/logo.png",
  });
  render(<BusinessPageEditor businessId={1} />);
  fireEvent.click(await screen.findByRole("button", { name: "remove business-logo" }));
  const update = businessApi.updateBusiness as jest.Mock;
  update.mockClear();
  mockToast.showSuccess.mockClear();
  fireEvent.click(screen.getByRole("button", { name: /save changes/i }));
  await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalled());
  expect(update.mock.calls[0][1]).toMatchObject({ clear_logo: true });
  expect(update.mock.calls[0][1]).not.toHaveProperty("logo");

  // The saved state is the new baseline: another edit does not clear again.
  fireEvent.click(await screen.findByRole("button", { name: "remove business-logo" }));
  fireEvent.click(screen.getByRole("button", { name: /save changes/i }));
  await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(2));
  expect(update).toHaveBeenCalledTimes(1);
});
