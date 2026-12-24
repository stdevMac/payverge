/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import CurrencySettings, {
  type CurrencySettingsHandle,
} from "@/components/business/CurrencySettings";
import { businessApi } from "@/api/business";

const mockUpdateLanguages = jest.fn();
jest.mock("@/api/business", () => ({
  businessApi: { getBusiness: jest.fn(), updateBusiness: jest.fn() },
}));
jest.mock("@/api/currency", () => ({
  ...jest.requireActual("@/api/currency"),
  getSupportedCurrencies: jest.fn().mockResolvedValue([
    { code: "USD", name: "US Dollar", symbol: "$" },
  ]),
  getSupportedLanguages: jest.fn().mockResolvedValue([
    { code: "en", name: "English", native_name: "English" },
    { code: "es", name: "Spanish", native_name: "Español" },
  ]),
  getBusinessLanguages: jest
    .fn()
    .mockResolvedValue([{ language_code: "en", is_default: true }]),
  updateBusinessLanguages: (...args: unknown[]) => mockUpdateLanguages(...args),
  convertAmount: jest.fn().mockResolvedValue({ converted_amount: 100 }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: jest.requireActual("@/i18n/getTranslation").getTranslation,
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

const getBusiness = businessApi.getBusiness as jest.Mock;

beforeEach(() => {
  jest.clearAllMocks();
  getBusiness.mockResolvedValue({
    default_currency: "USD",
    display_currency: "USD",
    timezone: "UTC",
  });
});

describe("CurrencySettings load and save", () => {
  it("offers a retry when the settings fail to load", async () => {
    getBusiness.mockRejectedValueOnce(new Error("down"));
    render(<CurrencySettings businessId={1} />);
    await userEvent.click(
      await screen.findByRole("button", { name: "Retry loading" }),
    );
    expect(await screen.findByText(/Spanish/)).toBeInTheDocument();
  });

  it("keeps the edit and its error on screen when the save fails", async () => {
    mockUpdateLanguages.mockRejectedValue(new Error("down"));
    const ref = React.createRef<CurrencySettingsHandle>();
    const onDirtyChange = jest.fn();
    render(
      <CurrencySettings ref={ref} businessId={1} onDirtyChange={onDirtyChange} />,
    );
    await userEvent.click(await screen.findByText(/Spanish/));
    await waitFor(() => expect(onDirtyChange).toHaveBeenLastCalledWith(true));
    await act(async () => {
      await ref.current?.save();
    });
    expect(mockUpdateLanguages).toHaveBeenCalled();
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
    expect(await screen.findByText(/failed to save language/i)).toBeInTheDocument();
  });

  it.each([
    ["America/Bogota", "Bogotá"],
    ["Pacific/Easter", "Pacific/Easter"],
  ])("shows the saved timezone %s", async (timezone, label) => {
    getBusiness.mockResolvedValue({
      default_currency: "USD",
      display_currency: "USD",
      timezone,
    });
    render(<CurrencySettings businessId={1} />);
    expect(await screen.findByTestId("venue-timezone-select")).toHaveTextContent(
      label,
    );
  });

  it("saves only the time setting that was edited", async () => {
    // No service_day_start_minute in the answer: the form cannot know it.
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    fireEvent.click(await screen.findByTestId("venue-timezone-select"));
    fireEvent.click(await screen.findByRole("option", { name: "Bogotá" }));
    await waitFor(() =>
      expect(screen.getByTestId("venue-timezone-select")).toHaveTextContent(
        "Bogotá",
      ),
    );
    await act(async () => {
      await ref.current?.save();
    });
    expect(businessApi.updateBusiness).toHaveBeenCalledTimes(1);
    expect(businessApi.updateBusiness).toHaveBeenCalledWith(1, {
      timezone: "America/Bogota",
    });
  });

  it("still offers an unlisted zone after another one is picked and saved", async () => {
    getBusiness.mockResolvedValue({
      default_currency: "USD",
      display_currency: "USD",
      timezone: "Pacific/Easter",
    });
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    const pick = async (zone: string) => {
      fireEvent.click(await screen.findByTestId("venue-timezone-select"));
      fireEvent.click(await screen.findByRole("option", { name: zone }));
      await waitFor(() =>
        expect(screen.getByTestId("venue-timezone-select")).toHaveTextContent(
          zone,
        ),
      );
    };

    await pick("Bogotá");
    await act(async () => {
      await ref.current?.save();
    });
    await pick("Pacific/Easter");
  });
});
