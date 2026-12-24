/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";

import InventoryManager from "@/components/business/InventoryManager";
import { getBusiness, getMenu } from "@/api/business";
import { inventoryApi } from "@/api/inventory";
import { useBusinessAccess } from "@/hooks/useBusinessAccess";

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockIsStaff }),
}));
let mockIsStaff = false;
let mockPermissions: string[] = [];
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({
    permissions: mockPermissions,
    isLoading: false,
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
    createItem: jest.fn(),
    updateItem: jest.fn(),
    deleteItem: jest.fn(),
    replaceRecipe: jest.fn(),
    createAdjustment: jest.fn(),
  },
}));
jest.mock("@/hooks/useBusinessAccess", () => ({ useBusinessAccess: jest.fn() }));

describe("InventoryManager — permissions and failed loads", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockIsStaff = false;
    mockPermissions = [];
    window.history.replaceState(null, "", "/");
    (useBusinessAccess as jest.Mock).mockReturnValue({
      access: null,
      loading: false,
      error: null,
      hasAccess: true,
      isSuspended: false,
      lockState: "active",
      aiConfigured: false,
      refetch: jest.fn(),
    });
    (getMenu as jest.Mock).mockResolvedValue({
      categories: [],
      parsed_categories: [],
    });
    (getBusiness as jest.Mock).mockResolvedValue({ default_currency: "USD" });
    (inventoryApi.getSettings as jest.Mock).mockResolvedValue({
      inventory_enabled: true,
      auto_deduct_on_order_approval: true,
      low_stock_warnings_enabled: true,
      availability_sync_mode: "warn",
    });
    (inventoryApi.listItems as jest.Mock).mockResolvedValue([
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
    ]);
    (inventoryApi.listRecipes as jest.Mock).mockResolvedValue([]);
    (inventoryApi.listMovements as jest.Mock).mockResolvedValue([]);
    (inventoryApi.getSummary as jest.Mock).mockResolvedValue({
      settings: {
        inventory_enabled: true,
        auto_deduct_on_order_approval: true,
        low_stock_warnings_enabled: true,
        availability_sync_mode: "warn",
      },
      total_items: 1,
      low_stock_items: 0,
      out_of_stock_items: 0,
      total_recipes: 0,
      menu_items_tracked: 0,
      menu_items_low_stock: 0,
      menu_items_out_of_stock: 0,
      low_stock_details: [],
      out_of_stock_details: [],
      menu_item_statuses: [],
    });
    (inventoryApi.deleteItem as jest.Mock).mockResolvedValue({});
  });

  it("shows the stock to a role that may not read recipes", async () => {
    mockIsStaff = true;
    mockPermissions = ["inventory:read"];
    (inventoryApi.listRecipes as jest.Mock).mockRejectedValue({
      response: { status: 403 },
    });
    render(<InventoryManager businessId={42} />);

    expect(await screen.findByText("Tomatoes")).toBeInTheDocument();
    expect(inventoryApi.listRecipes).not.toHaveBeenCalled();
    expect(screen.queryByRole("tab", { name: "Recipes" })).not.toBeInTheDocument();
    for (const name of ["Edit", "Delete"]) {
      expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
    }
    expect(
      screen.queryByTestId("inventory-add-item-button"),
    ).not.toBeInTheDocument();
  });

  it("shows an error with retry, not the activation card, when the load fails", async () => {
    (inventoryApi.listItems as jest.Mock).mockRejectedValueOnce(new Error("down"));
    render(<InventoryManager businessId={42} />);

    expect(await screen.findByTestId("inventory-load-failed")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Tomatoes")).toBeInTheDocument();
  });

  it("forgets the recipe links of a deleted ingredient", async () => {
    const recipe = (id: number, inventory_item_id: number) => ({
      id,
      business_id: 42,
      menu_item_id: "dish",
      menu_item_name: "Salad",
      inventory_item_id,
      quantity_required: 1,
    });
    const item = (id: number, name: string) => ({
      id,
      business_id: 42,
      name,
      unit: "kg",
      current_quantity: 5,
      reorder_threshold: 2,
      cost_per_unit: 1.5,
      is_active: true,
    });
    (inventoryApi.listItems as jest.Mock).mockResolvedValue([
      item(11, "Tomatoes"),
      item(12, "Onions"),
    ]);
    (inventoryApi.listRecipes as jest.Mock).mockResolvedValue([
      recipe(1, 11),
      recipe(2, 12),
    ]);
    (inventoryApi.replaceRecipe as jest.Mock).mockResolvedValue({});
    (getMenu as jest.Mock).mockResolvedValue({
      parsed_categories: [
        { id: "c", name: "Starters", items: [{ id: "dish", name: "Salad", price: 5 }] },
      ],
    });
    render(<InventoryManager businessId={42} />);

    const row = (await screen.findByText("Tomatoes")).closest("tr")!;
    fireEvent.click(within(row).getByRole("button", { name: "Delete" }));
    await screen.findByText("Delete inventory item?");
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" }),
    );
    await waitFor(() =>
      expect(screen.queryByText("Tomatoes")).not.toBeInTheDocument(),
    );

    fireEvent.click(screen.getByRole("tab", { name: "Recipes" }));
    const picker = await screen.findByRole("combobox", { name: /menu item/i });
    act(() => picker.focus());
    fireEvent.change(picker, { target: { value: "Salad" } });
    fireEvent.click(await screen.findByRole("option", { name: "Salad" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save Recipe" }));

    await waitFor(() => expect(inventoryApi.replaceRecipe).toHaveBeenCalled());
    expect((inventoryApi.replaceRecipe as jest.Mock).mock.calls[0][3]).toEqual([
      { inventory_item_id: 12, quantity_required: 1 },
    ]);
  });
});
