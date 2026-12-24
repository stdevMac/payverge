/**
 * Offer dates are calendar days in the venue's timezone: the form sends plain
 * YYYY-MM-DD, and opening and saving an offer never moves its dates, whatever
 * timezone the browser is in.
 *
 * @jest-environment jsdom
 */
import React from "react";
import {
  render as rtlRender,
  screen,
  fireEvent,
  waitFor,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const render = (ui: React.ReactElement) => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return rtlRender(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>,
  );
};

const mockGetOffers = jest.fn();
const mockGetBundles = jest.fn();
const mockGetMenu = jest.fn();
const mockGetBusiness = jest.fn();
const mockUpdateOffer = jest.fn();

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getOffers: (...a: unknown[]) => mockGetOffers(...a),
    getBundles: (...a: unknown[]) => mockGetBundles(...a),
    getMenu: (...a: unknown[]) => mockGetMenu(...a),
    deleteOffer: jest.fn(),
    createOffer: jest.fn(),
    updateOffer: (...a: unknown[]) => mockUpdateOffer(...a),
  },
  getBusiness: (...a: unknown[]) => mockGetBusiness(...a),
}));

jest.mock("@/api/currency", () => ({
  formatCurrency: (amount: number) => `$${(amount || 0).toFixed(2)}`,
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("../ImageUpload", () => ({
  __esModule: true,
  default: () => null,
}));

import OffersManager from "../OffersManager";

const NS = "businessDashboard.dashboard.menuBuilder.offersManager";

const offer = {
  id: 7,
  name: "Summer Special",
  description: "",
  image: "",
  code: "",
  discount_type: "percentage",
  discount_value: 10,
  is_active: true,
  start_date: "2026-08-10T12:00:00.000Z",
  end_date: "2026-08-20T12:00:00.000Z",
  weekday_mask: 127,
  applicable_to: "all",
  target_id: undefined,
};

beforeEach(() => {
  jest.clearAllMocks();
  mockGetOffers.mockResolvedValue([offer]);
  mockGetBundles.mockResolvedValue([]);
  mockGetMenu.mockResolvedValue({ categories: [] });
  mockGetBusiness.mockResolvedValue({ default_currency: "USD" });
  mockUpdateOffer.mockResolvedValue({});
});

async function openEditorAndSave() {
  render(<OffersManager businessId={1} />);
  fireEvent.click(await screen.findByLabelText(`${NS}.editOfferAria`));
  const start = (await screen.findByLabelText(
    `${NS}.form.startDateLabel`,
  )) as HTMLInputElement;
  const end = screen.getByLabelText(
    `${NS}.form.endDateLabel`,
  ) as HTMLInputElement;
  const shown = [start.value, end.value];
  fireEvent.click(
    screen.getByText(`${NS}.buttons.update`).closest("button") as HTMLButtonElement,
  );
  await waitFor(() => expect(mockUpdateOffer).toHaveBeenCalled());
  return { shown, payload: mockUpdateOffer.mock.calls[0][2] };
}

describe("OffersManager venue calendar dates", () => {
  it.each([
    // Stored by the server: first and last instant of the venue-local days.
    ["America/Argentina/Buenos_Aires", "2026-12-01T03:00:00Z", "2027-01-01T02:59:59.999999Z"],
    ["Asia/Tokyo", "2026-11-30T15:00:00Z", "2026-12-31T14:59:59.999999Z"],
    ["Pacific/Auckland", "2026-11-30T11:00:00Z", "2026-12-31T10:59:59.999999Z"],
    // Saved before dates were resolved in the venue timezone.
    ["America/Argentina/Buenos_Aires", "2026-12-01T00:00:00Z", "2026-12-31T23:59:59Z"],
    ["Asia/Tokyo", "2026-12-01T00:00:00Z", "2026-12-31T23:59:59Z"],
  ])("keeps the picked days in %s (%s to %s)", async (timezone, start_date, end_date) => {
    mockGetBusiness.mockResolvedValue({ default_currency: "USD", timezone });
    mockGetOffers.mockResolvedValue([{ ...offer, start_date, end_date }]);

    const { shown, payload } = await openEditorAndSave();

    expect(shown).toEqual(["2026-12-01", "2026-12-31"]);
    expect(payload).toMatchObject({
      start_date: "2026-12-01",
      end_date: "2026-12-31",
    });
  });
});
