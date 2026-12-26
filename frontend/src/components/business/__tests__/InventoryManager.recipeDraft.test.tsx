/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

import InventoryManager from "@/components/business/InventoryManager";
import { getBusiness, getMenu } from "@/api/business";
import { inventoryApi } from "@/api/inventory";

let mockLocale = "en";
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: mockLocale, setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    hasAccess: true,
    loading: false,
    isSuspended: false,
    lockState: "active",
  }),
}));
jest.mock("@/api/business", () => ({
  getMenu: jest.fn(),
  getBusiness: jest.fn(),
}));
jest.mock("@/api/inventory", () => ({
  inventoryApi: {
    getSettings: jest.fn(),
    updateSettings: jest.fn(),
    listItems: jest.fn(),
    listRecipes: jest.fn(),
    listMovements: jest.fn(),
    getSummary: jest.fn(),
    replaceRecipe: jest.fn(),
  },
}));

const recipe = (quantity_required: number) => ({
  id: 1,
  business_id: 42,
  menu_item_id: "dish",
  menu_item_name: "Salad",
  inventory_item_id: 11,
  quantity_required,
});

const api = inventoryApi as jest.Mocked<typeof inventoryApi>;
const quantity = () =>
  screen.getByLabelText(/recipes\.quantityPerSale/) as HTMLInputElement;

async function openRecipe() {
  const view = render(<InventoryManager businessId={42} />);
  fireEvent.click(await screen.findByRole("tab", { name: /tabs\.recipes/ }));
  const picker = await screen.findByRole("combobox", {
    name: /recipes\.menuItem/,
  });
  act(() => picker.focus());
  fireEvent.change(picker, { target: { value: "Salad" } });
  fireEvent.click(await screen.findByRole("option", { name: "Salad" }));
  await screen.findByRole("button", { name: /recipes\.saveRecipe/ });
  return view;
}

describe("InventoryManager — recipe editor", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockLocale = "en";
    window.history.replaceState(null, "", "/");
    (getMenu as jest.Mock).mockResolvedValue({
      parsed_categories: [
        {
          id: "c",
          name: "Starters",
          items: [{ id: "dish", name: "Salad", price: 5 }],
        },
      ],
    });
    (getBusiness as jest.Mock).mockResolvedValue({ default_currency: "EUR" });
    api.getSettings.mockResolvedValue({ inventory_enabled: true } as never);
    api.listItems.mockResolvedValue([
      {
        id: 11,
        business_id: 42,
        name: "Tomatoes",
        unit: "kg",
        current_quantity: 5,
        reorder_threshold: 2,
        cost_per_unit: 1.5,
        is_active: true,
      },
    ] as never);
    api.listMovements.mockResolvedValue([]);
    api.listRecipes.mockResolvedValue([recipe(0.35)] as never);
    api.getSummary.mockResolvedValue({
      settings: { inventory_enabled: true },
      menu_item_statuses: [],
      item_health: [],
    } as never);
    api.replaceRecipe.mockResolvedValue({} as never);
  });

  it("keeps an unsaved quantity when the language changes, and saves it", async () => {
    const view = await openRecipe();
    expect(quantity()).toHaveValue("0.35");
    fireEvent.change(quantity(), { target: { value: "0.5" } });

    mockLocale = "es";
    view.rerender(<InventoryManager businessId={42} />);
    await waitFor(() => expect(quantity()).toHaveValue("0,5"));

    api.listRecipes.mockResolvedValue([recipe(0.5)] as never);
    fireEvent.click(screen.getByRole("button", { name: /recipes\.saveRecipe/ }));
    await waitFor(() => expect(api.replaceRecipe).toHaveBeenCalled());
    expect(api.replaceRecipe.mock.calls[0][3]).toEqual([
      { inventory_item_id: 11, quantity_required: 0.5 },
    ]);
  });

  it("shows and saves a saved decimal in Spanish", async () => {
    mockLocale = "es";
    await openRecipe();
    expect(quantity()).toHaveValue("0,35");
    fireEvent.click(screen.getByRole("button", { name: /recipes\.saveRecipe/ }));
    await waitFor(() => expect(api.replaceRecipe).toHaveBeenCalled());
    expect(api.replaceRecipe.mock.calls[0][3]).toEqual([
      { inventory_item_id: 11, quantity_required: 0.35 },
    ]);
  });

  it("takes the saved values after a save", async () => {
    await openRecipe();
    fireEvent.change(quantity(), { target: { value: "0.50" } });
    api.listRecipes.mockResolvedValue([recipe(0.5)] as never);
    fireEvent.click(screen.getByRole("button", { name: /recipes\.saveRecipe/ }));
    await waitFor(() => expect(quantity()).toHaveValue("0.5"));
  });

  it("asks what 1.500 means instead of saving one and a half", async () => {
    mockLocale = "es";
    await openRecipe();
    fireEvent.change(quantity(), { target: { value: "1.500" } });
    fireEvent.click(screen.getByRole("button", { name: /recipes\.saveRecipe/ }));
    expect(await screen.findByText(/errors\.ambiguousQuantity/)).toBeInTheDocument();
    expect(api.replaceRecipe).not.toHaveBeenCalled();
  });
});
