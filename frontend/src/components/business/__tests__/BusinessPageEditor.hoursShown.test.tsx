/** @jest-environment jsdom */
// The first saved hours are shown to guests, and hidden hours say so. A save
// sends the weekly hours and the closed dates only when each was changed.
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";

jest.mock("next/navigation", () =>
  require("@/test/nextNavigationMock").createStatefulNavigationMock(),
);
jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return { useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }), getTranslation: actual.getTranslation };
});
// The real useToast returns stable callbacks. A fresh jest.fn() per render
// changes loadData's identity every render and reloads the page in a loop.
jest.mock("@/contexts/ToastContext", () => {
  const toast = { showSuccess: jest.fn(), showError: jest.fn() };
  return { useToast: () => toast };
});
jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    business: {
      getBusinessPlugins: jest.fn().mockResolvedValue({ plugins: [] }),
    },
  },
}));
jest.mock("@/hooks/useBusinessAccess", () => ({ useBusinessAccess: () => ({ hasAccess: true, loading: false }) }));
jest.mock("@/components/business/DesignCustomization", () => ({ __esModule: true, default: () => <div data-testid="design-panel" /> }));


jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn().mockResolvedValue({ name: "Demo", custom_url: "demo", business_page_enabled: true, welcome_message: "WM", design_settings: { primary_color: "#111111" } }),
    getBusinessGalleryImages: jest.fn().mockResolvedValue([]),
    getBusinessOperatingHours: jest.fn().mockResolvedValue([]),
    getBusinessSpecialFeatures: jest.fn().mockResolvedValue([]),
    updateBusiness: jest.fn().mockResolvedValue({}),
    updateBusinessOperatingHours: jest.fn().mockResolvedValue({}),
    getBusinessOperatingExceptions: jest.fn().mockResolvedValue([]),
    updateBusinessOperatingExceptions: jest.fn().mockResolvedValue({}),
    updateBusinessSpecialFeatures: jest.fn().mockResolvedValue({}),
    updateBusinessGalleryImages: jest.fn().mockResolvedValue({}),
    updateBusinessDesignSettings: jest.fn().mockResolvedValue({}),
  },
  checkCustomURLAvailability: jest.fn().mockResolvedValue({ available: true }),
}));

import { resetTestUrl } from "@/test/nextNavigationMock";
import BusinessPageEditor from "@/components/business/BusinessPageEditor";
import { businessApi } from "@/api/business";

const api = businessApi as unknown as Record<string, jest.Mock>;
const venue = { name: "Demo", custom_url: "demo", business_page_enabled: true };
const hours = Array.from({ length: 7 }, (_, day_of_week) => ({
  day_of_week,
  open_time: "11:00",
  close_time: "22:00",
  is_closed: false,
}));

async function openHours() {
  resetTestUrl("/business/1/dashboard?tab=business-page&section=operations");
  render(<BusinessPageEditor businessId={1} />);
  await screen.findByRole("tab", { name: /hours/i, selected: true });
}
const save = async () => {
  fireEvent.click(await screen.findByRole("button", { name: /^save/i }));
  await waitFor(() => expect(api.updateBusiness).toHaveBeenCalled());
  return api.updateBusiness.mock.calls.map(([, body]) => body);
};

beforeEach(() => jest.clearAllMocks());

it("shows the first hours to guests", async () => {
  api.getBusiness.mockResolvedValue({ ...venue, show_operating_hours: false });
  api.getBusinessOperatingHours.mockResolvedValue([]);
  await openHours();
  fireEvent.click(await screen.findByRole("button", { name: /11.*(10|22)/ }));
  expect(await save()).toContainEqual(
    expect.objectContaining({ show_operating_hours: true }),
  );
});

it("says that saved hours are hidden, and shows them on request", async () => {
  api.getBusiness.mockResolvedValue({ ...venue, show_operating_hours: false });
  api.getBusinessOperatingHours.mockResolvedValue(hours);
  await openHours();
  const note = await screen.findByText(/guests don.t see your hours/i);
  fireEvent.click(await screen.findByRole("button", { name: "Show them" }));
  await waitFor(() => expect(note).not.toBeInTheDocument());
  expect(await save()).toContainEqual(
    expect.objectContaining({ show_operating_hours: true }),
  );
});

describe("hours and closed dates, each stored as one list", () => {
  const putHours = api.updateBusinessOperatingHours;
  const putDates = api.updateBusinessOperatingExceptions;
  const closing = async (value: string) =>
    fireEvent.change((await screen.findAllByLabelText("Closes"))[0], {
      target: { value },
    });
  const label = async (value: string) =>
    fireEvent.change(await screen.findByLabelText(/^label/i), {
      target: { value },
    });
  const saved = async (times: number) => {
    fireEvent.click(await screen.findByRole("button", { name: /^save/i }));
    await waitFor(() =>
      expect(
        mockToast().showSuccess.mock.calls.length +
          mockToast().showError.mock.calls.length,
      ).toBe(times),
    );
  };
  const mockToast = () =>
    require("@/contexts/ToastContext").useToast() as Record<string, jest.Mock>;

  beforeEach(async () => {
    api.getBusiness.mockResolvedValue({ ...venue, show_operating_hours: true });
    // As the server sends them: with ids, and real times on a closed day.
    api.getBusinessOperatingHours.mockResolvedValue(
      hours.map((row) => ({ ...row, id: row.day_of_week + 1, is_closed: row.day_of_week === 1 })),
    );
    api.getBusinessOperatingExceptions.mockResolvedValue([
      { id: 5, exception_date: "2027-01-01", is_closed: true, label: "New Year" },
    ]);
    await openHours();
  });

  it("changing a closing time does not send closed dates", async () => {
    await closing("23:00");
    await saved(1);
    expect(putHours).toHaveBeenCalledTimes(1);
    // Only the day that was edited: another window may have changed the rest.
    const { changes, removed } = putHours.mock.calls[0][1];
    expect(new Set(changes.map((row: { day_of_week: number }) => row.day_of_week)).size).toBe(1);
    expect(changes[0]).toMatchObject({ close_time: "23:00" });
    expect(removed).toEqual([]);
    expect(putDates).not.toHaveBeenCalled();

    // Changed and put back: nothing to send.
    await closing("21:00");
    await closing("23:00");
    await saved(2);
    expect(putHours).toHaveBeenCalledTimes(1);
  });

  it("changing a closed date does not send the weekly hours", async () => {
    await label("Closed");
    await saved(1);
    expect(putHours).not.toHaveBeenCalled();
    expect(putDates).toHaveBeenCalledTimes(1);
    expect(putDates.mock.calls[0][1]).toEqual({
      changes: [
        expect.objectContaining({ exception_date: "2027-01-01", label: "Closed" }),
      ],
      removed: [],
    });
  });

  it("sends a list again after its save failed, even when it was put back", async () => {
    putDates.mockRejectedValueOnce(new Error("timeout"));
    await closing("23:00");
    await label("Closed");
    await saved(1);
    await label("New Year");
    await saved(2);
    // The hours were stored the first time, so only the dates go again.
    expect(putHours).toHaveBeenCalledTimes(1);
    expect(putDates).toHaveBeenCalledTimes(2);

    putHours.mockRejectedValueOnce(new Error("timeout"));
    await closing("21:00");
    await saved(3);
    await closing("23:00");
    await saved(4);
    expect(putHours).toHaveBeenCalledTimes(3);
    expect(putDates).toHaveBeenCalledTimes(2);
  });
});
