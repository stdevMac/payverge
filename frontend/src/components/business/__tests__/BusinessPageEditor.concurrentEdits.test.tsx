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

describe("contact details, each part saved on its own", () => {
  const field = (name: RegExp) => screen.findByLabelText(name);
  const change = async (name: RegExp, value: string) =>
    fireEvent.change(await field(name), { target: { value } });

  beforeEach(() => {
    resetTestUrl("/business/1/dashboard?tab=business-page&section=contact");
    render(<BusinessPageEditor businessId={1} />);
  });
  afterEach(() => resetTestUrl("/"));

  it("sends only the changed social link, also after a failed save", async () => {
    update.mockRejectedValueOnce(new Error("timeout"));
    await change(/tiktok/i, "venue");
    save();
    await waitFor(() => expect(mockToast.showError).toHaveBeenCalled());
    expect(update.mock.calls[0][1]).toEqual({ social_media_changes: { tiktok: "venue" } });

    // Cleared again: the failed save may have stored it.
    await change(/tiktok/i, "");
    save();
    await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(1));
    expect(update.mock.calls[1][1]).toEqual({ social_media_changes: { tiktok: "" } });

    // Typed and emptied: this window has nothing to say about the link.
    await change(/tiktok/i, "x");
    await change(/tiktok/i, "");
    save();
    await waitFor(() => expect(mockToast.showSuccess).toHaveBeenCalledTimes(2));
    expect(update).toHaveBeenCalledTimes(2);
  });

  it("sends only the changed part of the address, also after a failed save", async () => {
    update.mockRejectedValueOnce(new Error("timeout"));
    await change(/street/i, "2 Main");
    save();
    await waitFor(() => expect(mockToast.showError).toHaveBeenCalled());
    expect(update.mock.calls[0][1]).toEqual({ address: { street: "2 Main" } });
    await change(/street/i, "1 Main");
    save();
    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
    expect(update.mock.calls[1][1]).toEqual({ address: { street: "1 Main" } });
  });
});
