/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { resetTestUrl } from "@/test/nextNavigationMock";

// #225: Business Page sub-tabs are URL-backed; need a stateful navigation mock.
jest.mock("next/navigation", () =>
  require("@/test/nextNavigationMock").createStatefulNavigationMock(),
);

jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return { useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }), getTranslation: actual.getTranslation };
});
// Stable mock return objects keep loadData identity stable (no transient spinner).
const mockToast = { showSuccess: jest.fn(), showError: jest.fn() };
jest.mock("@/contexts/ToastContext", () => ({ useToast: () => mockToast }));
const mockTier = { hasAccess: true, loading: false };
jest.mock("@/hooks/useBusinessAccess", () => ({ useBusinessAccess: () => mockTier }));
jest.mock("@/components/business/DesignCustomization", () => ({ __esModule: true, default: () => <div data-testid="design-panel" /> }));
// Reviews tab loads enabled plugins — mock to avoid AggregateError/XHR noise.
jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    business: {
      getBusinessPlugins: jest.fn().mockResolvedValue({ plugins: [] }),
    },
  },
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn().mockResolvedValue({
      name: "Demo", custom_url: "demo", business_page_enabled: true,
      phone: "", website: "", timezone: "Pacific/Easter",
      address: { street: "", city: "", state: "", postal_code: "", country: "" },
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

// NextUI virtualizes long lists, and jsdom has no layout to show any row of one.
jest.mock("@/components/ui/LabelledSelect", () => {
  const actual = jest.requireActual("@/components/ui/LabelledSelect");
  return {
    LabelledSelect: (props: object) => (
      <actual.LabelledSelect {...props} isVirtualized={false} />
    ),
  };
});

import BusinessPageEditor from "@/components/business/BusinessPageEditor";

describe("BusinessPageEditor timezone picker", () => {
  it("still offers the venue's unlisted zone after another one is picked", async () => {
    resetTestUrl("/business/1/dashboard?tab=business-page&section=operations");
    render(<BusinessPageEditor businessId={1} />);
    const pick = async (zone: RegExp) => {
      const name = /^Business timezone/i;
      fireEvent.click(await screen.findByRole("button", { name }));
      fireEvent.click(await screen.findByRole("option", { name: zone }));
      await waitFor(() =>
        expect(screen.getByRole("button", { name })).toHaveTextContent(zone),
      );
    };

    await pick(/Bogotá/);
    await pick(/Pacific\/Easter/);
  });
});
