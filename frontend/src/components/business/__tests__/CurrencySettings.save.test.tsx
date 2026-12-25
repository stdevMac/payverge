/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import CurrencySettings, {
  type CurrencySettingsHandle,
} from "@/components/business/CurrencySettings";
import { businessApi } from "@/api/business";
import { getBusinessLanguages } from "@/api/currency";

const mockUpdateLanguages = jest.fn();
jest.mock("@/api/business", () => ({
  businessApi: { getBusiness: jest.fn(), updateBusiness: jest.fn() },
}));
jest.mock("@/api/currency", () => ({
  ...jest.requireActual("@/api/currency"),
  getSupportedCurrencies: jest.fn().mockResolvedValue([
    { code: "USD", name: "US Dollar", symbol: "$" },
    { code: "EUR", name: "Euro", symbol: "€" },
  ]),
  getSupportedLanguages: jest.fn().mockResolvedValue([
    { code: "en", name: "English", native_name: "English" },
    { code: "es", name: "Spanish", native_name: "Español" },
    { code: "pt", name: "Portuguese", native_name: "Português" },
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

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

const timezoneField = () =>
  screen.findByRole("combobox", { name: /business timezone/i });

/** Types part of a zone and takes the row that is left. */
async function pickZone(typed: string, row: RegExp) {
  const user = userEvent.setup();
  const field = await timezoneField();
  await user.click(field);
  await user.clear(field);
  await user.type(field, typed);
  await user.click(await screen.findByRole("option", { name: row }));
  await waitFor(() =>
    expect((field as HTMLInputElement).value).toMatch(row),
  );
}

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
  it("finds a timezone by its Spanish city name", async () => {
    render(<CurrencySettings businessId={1} />);
    await pickZone("tokio", /tokyo/i);
  });

  it("offers a retry when the settings fail to load", async () => {
    getBusiness.mockRejectedValueOnce(new Error("down"));
    render(<CurrencySettings businessId={1} />);
    await userEvent.click(
      await screen.findByRole("button", { name: "Retry loading" }),
    );
    expect(await screen.findByText(/Spanish/)).toBeInTheDocument();
  });

  it.each([
    ["es", "es"],
    ["xx", "en"], // a language we do not offer could not be saved
  ])("a new venue in %s keeps %s as default when one is added", async (created, kept) => {
    getBusiness.mockResolvedValue({ default_language: created });
    (getBusinessLanguages as jest.Mock).mockResolvedValueOnce([]);
    mockUpdateLanguages.mockResolvedValue(undefined);
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    await userEvent.click(await screen.findByText("Portuguese"));
    await act(async () => {
      await ref.current?.save();
    });
    expect(mockUpdateLanguages).toHaveBeenCalledWith(1, {
      language_codes: [kept, "pt"],
      default_code: kept,
    });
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
    ["America/Bogota", "Bogotá (UTC-5)"],
    ["Pacific/Easter", "Pacific/Easter"],
  ])("shows the saved timezone %s", async (timezone, label) => {
    getBusiness.mockResolvedValue({
      default_currency: "USD",
      display_currency: "USD",
      timezone,
    });
    render(<CurrencySettings businessId={1} />);
    expect(await timezoneField()).toHaveValue(label);
  });

  it("saves only the time setting that was edited", async () => {
    // No service_day_start_minute in the answer: the form cannot know it.
    const ref = React.createRef<CurrencySettingsHandle>();
    const onSaved = jest.fn();
    render(<CurrencySettings ref={ref} businessId={1} onSaved={onSaved} />);
    await pickZone("bogota", /Bogotá/);
    expect(onSaved).not.toHaveBeenCalled();
    await act(async () => {
      await ref.current?.save();
    });
    expect(businessApi.updateBusiness).toHaveBeenCalledTimes(1);
    expect(businessApi.updateBusiness).toHaveBeenCalledWith(1, {
      timezone: "America/Bogota",
    });
    // The rest of the dashboard reads the zone too.
    expect(onSaved).toHaveBeenCalledTimes(1);
  });

  it("finds a zone by its country and keeps it when the field is only emptied", async () => {
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    await pickZone("argentina/buenos", /Buenos Aires/);
    const user = userEvent.setup();
    await user.clear(await timezoneField());
    await user.tab();
    expect((await timezoneField() as HTMLInputElement).value).toMatch(/Buenos Aires/);
    await act(async () => {
      await ref.current?.save();
    });
    expect(businessApi.updateBusiness).toHaveBeenCalledWith(1, {
      timezone: "America/Argentina/Buenos_Aires",
    });
  });

  it("shows the chosen service day as a time, not as minutes", async () => {
    getBusiness.mockResolvedValue({
      default_currency: "USD",
      display_currency: "USD",
      timezone: "UTC",
      service_day_start_minute: 240,
    });
    render(<CurrencySettings businessId={1} />);
    const field = await screen.findByTestId("venue-service-day-select");
    expect(field).toHaveTextContent("4:00 AM");
    expect(field).not.toHaveTextContent("240");
  });

  it("still offers an unlisted zone after another one is picked and saved", async () => {
    getBusiness.mockResolvedValue({
      default_currency: "USD",
      display_currency: "USD",
      timezone: "Pacific/Easter",
    });
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    await pickZone("bogota", /Bogotá/);
    await act(async () => {
      await ref.current?.save();
    });
    await pickZone("easter", /Pacific\/Easter/);
  });

  const pickCurrency = async (label: RegExp) => {
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: label }));
    await user.click(await screen.findByRole("option", { name: /EUR/ }));
  };

  it("saves the currency and the timezone one after the other", async () => {
    let running = 0;
    let together = 0;
    (businessApi.updateBusiness as jest.Mock).mockImplementation(async () => {
      running += 1;
      together = Math.max(together, running);
      await new Promise((resolve) => setTimeout(resolve, 5));
      running -= 1;
    });
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    await pickCurrency(/display currency/i);
    await pickZone("bogota", /Bogotá/);
    await act(async () => {
      expect(await ref.current?.save()).toEqual([]);
    });
    expect(businessApi.updateBusiness).toHaveBeenCalledTimes(2);
    expect(together).toBe(1);
  });

  it("names the section that was not saved", async () => {
    (businessApi.updateBusiness as jest.Mock).mockImplementation(
      async (_id: number, data: object) => {
        if ("timezone" in data) throw new Error("down");
      },
    );
    const ref = React.createRef<CurrencySettingsHandle>();
    const onDirtyChange = jest.fn();
    render(
      <CurrencySettings ref={ref} businessId={1} onDirtyChange={onDirtyChange} />,
    );
    await pickCurrency(/display currency/i);
    await pickZone("bogota", /Bogotá/);
    await act(async () => {
      expect(await ref.current?.save()).toEqual(["Venue time"]);
    });
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
  });

  it("asks before the pricing currency changes and says what is still open", async () => {
    (businessApi.updateBusiness as jest.Mock).mockRejectedValue({
      isAxiosError: true,
      response: {
        status: 409,
        data: { code: "pricing_currency_in_use", open_bills: 2, drawer_open: true },
      },
    });
    const ref = React.createRef<CurrencySettingsHandle>();
    render(<CurrencySettings ref={ref} businessId={1} />);
    await pickCurrency(/default currency/i);

    let saving: Promise<string[]> | undefined;
    act(() => {
      saving = ref.current?.save();
    });
    await userEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await act(async () => expect(await saving).toEqual([]));
    expect(businessApi.updateBusiness).not.toHaveBeenCalled();

    act(() => {
      saving = ref.current?.save();
    });
    await userEvent.click(
      await screen.findByRole("button", { name: "Change currency" }),
    );
    await act(async () => expect(await saving).toEqual(["Currency Settings"]));
    expect(businessApi.updateBusiness).toHaveBeenCalledWith(1, {
      default_currency: "EUR",
    });
    expect(
      screen.getByText(/open bills \(2\) and close the cash drawer/),
    ).toBeInTheDocument();
  });
});
