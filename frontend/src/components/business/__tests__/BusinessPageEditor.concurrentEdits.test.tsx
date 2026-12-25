/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, fireEvent, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () =>
  require("@/test/nextNavigationMock").createStatefulNavigationMock(),
);
jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return { useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }), getTranslation: actual.getTranslation };
});
const mockToast = { showSuccess: jest.fn(), showError: jest.fn() };
jest.mock("@/contexts/ToastContext", () => ({ useToast: () => mockToast }));
jest.mock("@/hooks/useBusinessAccess", () => ({ useBusinessAccess: () => ({ hasAccess: true, loading: false }) }));
jest.mock("@/components/business/DesignCustomization", () => ({ __esModule: true, default: () => null }));
jest.mock("@/api/plugins", () => ({
  pluginAPI: { business: { getBusinessPlugins: jest.fn().mockResolvedValue({ plugins: [] }) } },
}));
jest.mock("@/api/publicBusiness", () => ({
  getBusinessByCustomUrl: jest.fn().mockResolvedValue(null),
}));
jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn().mockResolvedValue({
      name: "Demo", custom_url: "demo", business_page_enabled: true, phone: "+15550001111",
      // Stored with spaces and in another key order than the editor writes.
      social_media: '{ "facebook": "fb", "instagram": "ig" }',
      banner_images: '[ "https://cdn.example.com/a.jpg" ]',
      address: { street: "1 Main", city: "Lisbon", state: "", postal_code: "", country: "PT" },
      timezone: "Europe/Lisbon",
    }),
    getBusinessGalleryImages: jest.fn().mockResolvedValue([]),
    getBusinessOperatingHours: jest.fn().mockResolvedValue([]),
    getBusinessSpecialFeatures: jest.fn().mockResolvedValue([]),
    updateBusiness: jest.fn(),
  },
  checkCustomURLAvailability: jest.fn().mockResolvedValue({ available: true }),
}));

import { resetTestUrl } from "@/test/nextNavigationMock";
import BusinessPageEditor from "@/components/business/BusinessPageEditor";
import { businessApi } from "@/api/business";
import { hasUnsavedChanges } from "@/hooks/unsavedChangesRegistry";

const update = businessApi.updateBusiness as jest.Mock;
const welcomeInput = () => screen.findByRole("textbox", { name: /welcome message/i });
const type = async (value: string) =>
  fireEvent.change(await welcomeInput(), { target: { value } });
const save = () => fireEvent.click(screen.getByRole("button", { name: /save changes/i }));

beforeEach(() => {
  update.mockReset().mockResolvedValue({});
  mockToast.showSuccess.mockClear();
  mockToast.showError.mockClear();
});

it("sends only the fields the operator changed, and each change once", async () => {
  render(<BusinessPageEditor businessId={1} />);
  await type("Hi");
  save();
  await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(1));
  expect(update.mock.calls[0][1]).toEqual({ welcome_message: "Hi" });

  // Changed and put back: nothing to send, and the bar is clean again.
  await type("Hi!");
  await type("Hi");
  expect(hasUnsavedChanges()).toBe(true);
  save();
  await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(2));
  expect(update).toHaveBeenCalledTimes(1);
  await waitFor(() => expect(hasUnsavedChanges()).toBe(false));
});

it("re-sends a reverted field after a failed save, which may have been stored", async () => {
  update.mockRejectedValueOnce(new Error("timeout"));
  render(<BusinessPageEditor businessId={1} />);
  await type("Hi");
  save();
  await waitFor(() => expect(mockToast.showError).toHaveBeenCalled());
  await type("");
  save();
  await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
  expect(update.mock.calls[1][1]).toEqual({ welcome_message: "" });
});

it("keeps text typed while saving as unsaved, and sends it next time", async () => {
  let finish!: (v: unknown) => void;
  update.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
  render(<BusinessPageEditor businessId={1} />);
  await type("Hi");
  save();
  await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
  await type("Hi there");
  await act(async () => finish({}));

  await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(1));
  expect(hasUnsavedChanges()).toBe(true);
  save();
  await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
  expect(update.mock.calls[1][1]).toEqual({ welcome_message: "Hi there" });
  await waitFor(() => expect(hasUnsavedChanges()).toBe(false));
});

describe("social links, stored as one value", () => {
  const { getBusiness } = businessApi as unknown as Record<string, jest.Mock>;
  const link = (name: RegExp) => screen.findByLabelText(name);
  const sent = (call: number) => {
    const body = update.mock.calls[call][1];
    expect(Object.keys(body)).toEqual(["social_media"]);
    return JSON.parse(body.social_media);
  };

  it("keeps a link changed in another window, also after a failed save", async () => {
    const loaded = await getBusiness();
    resetTestUrl("/business/1/dashboard?tab=business-page&section=contact");
    render(<BusinessPageEditor businessId={1} />);
    const tiktok = await link(/tiktok/i);
    getBusiness.mockResolvedValue({
      ...loaded,
      social_media: '{"facebook":"newfb","instagram":"ig"}',
    });
    try {
      update.mockRejectedValueOnce(new Error("timeout"));
      fireEvent.change(tiktok, { target: { value: "venue" } });
      save();
      await waitFor(() => expect(mockToast.showError).toHaveBeenCalled());
      expect(sent(0)).toEqual({ facebook: "newfb", instagram: "ig", tiktok: "venue" });

      // Cleared again: the failed save may have stored it.
      fireEvent.change(tiktok, { target: { value: "" } });
      save();
      await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(1));
      expect(sent(1)).toEqual({ facebook: "newfb", instagram: "ig", tiktok: "" });

      fireEvent.change(await link(/instagram/i), { target: { value: "" } });
      save();
      await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(2));
      expect(sent(2)).toEqual({ facebook: "newfb", instagram: "" });
    } finally {
      resetTestUrl("/");
      getBusiness.mockResolvedValue(loaded);
    }
  });
});
